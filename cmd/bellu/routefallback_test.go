package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// fallbackFixture builds a registry over a catalog served by httptest that
// lists a routable provider (groq at apiURL), unroutable ones and a dedicated
// one (openrouter).
func fallbackFixture(t *testing.T, apiURL string, cfg *coreconfig.Config, env map[string]string) (*provider.Registry, *modelpick.Resolver) {
	t.Helper()
	body := fmt.Sprintf(`{
	 "groq":{"id":"groq","name":"Groq","npm":"@ai-sdk/groq","api":%q,"env":["GROQ_API_KEY"],
	   "models":{"llama":{"id":"llama","name":"Llama","tool_call":true,"limit":{"context":8000,"output":1000}}}},
	 "openrouter":{"id":"openrouter","name":"OpenRouter","npm":"@openrouter/ai-sdk-provider","env":["OPENROUTER_API_KEY"],
	   "models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
	 "watsonx":{"id":"watsonx","name":"watsonx","npm":"watsonx-ai-provider","env":["WATSONX_API_KEY"],
	   "models":{"w":{"id":"w","name":"W","limit":{"context":8000,"output":1000}}}},
	 "venice":{"id":"venice","name":"Venice","npm":"venice-ai-sdk-provider","env":["VENICE_API_KEY"],
	   "models":{"v":{"id":"v","name":"V","limit":{"context":8000,"output":1000}}}}
	}`, apiURL)
	csrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(csrv.Close)
	cat, err := catalog.New(catalog.Options{URL: csrv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	current := func() coreconfig.Config { return *cfg }
	creds := credential.Open(filepath.Join(t.TempDir(), "creds"))
	creds.SetEnv(keyEnv(current, func(id string) []string { return cat.Snapshot()[id].Env }), func(k string) string { return env[k] })
	reg, err := newProviders(current, creds, cat)
	if err != nil {
		t.Fatal(err)
	}
	r := modelpick.New(modelpick.Inputs{
		Config: current, Providers: reg, Credentials: creds,
		Models:   func(c coreconfig.Config) []catalog.Model { return cat.Models(c.Providers) },
		Routable: modelRoutable(reg, current, cat),
	})
	return reg, r
}

func streamText(t *testing.T, p provider.Provider, model string) string {
	t.Helper()
	var text string
	for part, err := range p.Stream(context.Background(), provider.Request{Model: model}) {
		if err != nil {
			t.Fatal(err)
		}
		if d, ok := part.(provider.TextDelta); ok {
			text += d.Text
		}
	}
	return text
}

func sseServer(t *testing.T, path *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*path = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFallbackProviderUsableAndStreams(t *testing.T) {
	var path string
	api := sseServer(t, &path)
	cfg := &coreconfig.Config{Providers: map[string]coreconfig.Provider{}}
	reg, r := fallbackFixture(t, api.URL+"/openai/v1", cfg, map[string]string{
		"GROQ_API_KEY": "gk", "WATSONX_API_KEY": "x", "VENICE_API_KEY": "y",
	})
	if !r.Usable("groq") {
		t.Fatal("groq with an env key must be usable")
	}
	if r.Usable("watsonx") || r.Usable("venice") {
		t.Fatal("watsonx and venice must not be usable")
	}
	if r.Usable("openrouter") {
		t.Fatal("openrouter without a key must not be usable")
	}
	p, ok := reg.Get("groq")
	if !ok {
		t.Fatal("no groq provider")
	}
	if got := streamText(t, p, "llama"); got != "hi" || path != "/openai/v1/chat/completions" {
		t.Fatalf("text=%q path=%q", got, path)
	}
	// The dedicated openrouter adapter wins over the fallback.
	or, _ := reg.Get("openrouter")
	if _, isRoute := or.(interface{ Serves(catalog.Model) bool }); isRoute {
		t.Fatal("openrouter must be the dedicated provider")
	}
}

func TestCustomProviderEndpoint(t *testing.T) {
	var path string
	api := sseServer(t, &path)
	cfg := &coreconfig.Config{Providers: map[string]coreconfig.Provider{
		"acme": {
			Endpoint: api.URL + "/v1", Env: []string{"ACME_KEY"},
			Models: map[string]coreconfig.ModelOverride{"fast": {}},
		},
	}}
	reg, r := fallbackFixture(t, api.URL, cfg, map[string]string{"ACME_KEY": "ak"})
	if !r.Usable("acme") {
		t.Fatal("custom provider with a key must be usable")
	}
	p, _ := reg.Get("acme")
	if got := streamText(t, p, "fast"); got != "hi" || !strings.HasSuffix(path, "/v1/chat/completions") {
		t.Fatalf("text=%q path=%q", got, path)
	}
	cfg.Providers = map[string]coreconfig.Provider{}
	if r.Usable("acme") {
		t.Fatal("custom provider must go away with its config")
	}
}
