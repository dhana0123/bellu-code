package azure

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"":                                      "",
		"   ":                                   "",
		"https://r.openai.azure.com":            "https://r.openai.azure.com/openai/v1",
		"https://r.openai.azure.com/":           "https://r.openai.azure.com/openai/v1",
		"https://r.openai.azure.com/openai":     "https://r.openai.azure.com/openai/v1",
		"https://r.openai.azure.com/openai/v1/": "https://r.openai.azure.com/openai/v1",
		" https://proxy.example/custom/v1 ":     "https://proxy.example/custom/v1",
	} {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// Without an endpoint the provider is not configured and a request fails
// with an error that names the setting, before any network use.
func TestNoEndpoint(t *testing.T) {
	p := New(Config{Endpoint: func() string { return "" }, APIKey: func() string { return "k" }})
	if p.Configured() || !p.NeedsCredentials() || p.ID() != "azure" {
		t.Fatalf("configured %v needs %v id %q", p.Configured(), p.NeedsCredentials(), p.ID())
	}
	_, err := streamprop.Collect(p.Stream(context.Background(), provider.Request{Model: "dep"}))
	pe, ok := err.(*provider.Error)
	if !ok || pe.Kind != provider.KindInvalidRequest || !strings.Contains(pe.Message, "providers.azure.endpoint") {
		t.Fatalf("err %#v", err)
	}
	if New(Config{}).Configured() {
		t.Fatal("nil Endpoint counts as configured")
	}
}

// The key goes in the api-key header, never as a bearer token; the
// deployment name is the model; the cache key is sent; a change of endpoint
// applies to the next request.
func TestStream(t *testing.T) {
	type seen struct{ path, key, auth, body string }
	ch := make(chan seen, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- seen{r.URL.Path, r.Header.Get("api-key"), r.Header.Get("Authorization"), string(b)}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"+
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var endpoint atomic.Value
	endpoint.Store(srv.URL)
	p := New(Config{Endpoint: func() string { return endpoint.Load().(string) }, APIKey: func() string { return "ak" }})
	if !p.Configured() {
		t.Fatal("not configured")
	}
	req := provider.Request{Model: "my-gpt", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}},
		Cache: provider.CachePlan{Key: "ses_1"}}
	parts, err := streamprop.Collect(p.Stream(context.Background(), req))
	if err != nil {
		t.Fatal(err)
	}
	s := <-ch
	if s.path != "/openai/v1/chat/completions" || s.key != "ak" || s.auth != "" {
		t.Fatalf("path %q api-key %q auth %q", s.path, s.key, s.auth)
	}
	if !strings.Contains(s.body, `"model":"my-gpt"`) || !strings.Contains(s.body, `"prompt_cache_key":"ses_1"`) {
		t.Fatalf("body %s", s.body)
	}
	if len(parts) == 0 {
		t.Fatal("no parts")
	}

	endpoint.Store(srv.URL + "/other/v1")
	if _, err := streamprop.Collect(p.Stream(context.Background(), req)); err != nil {
		t.Fatal(err)
	}
	if s := <-ch; s.path != "/other/v1/chat/completions" {
		t.Fatalf("after change: path %q", s.path)
	}
}
