package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// registryFixture builds the production registry over a catalog body.
func registryFixture(t *testing.T, body string, cfg *coreconfig.Config, env map[string]string) (*catalog.Catalog, *modelpick.Resolver, func(id string) bool) {
	t.Helper()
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
	if _, err := registerLocalProviders(reg, current, creds, cat, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	r := modelpick.New(modelpick.Inputs{
		Config: current, Providers: reg, Credentials: creds,
		Models:   func(c coreconfig.Config) []catalog.Model { return cat.Models(c.Providers) },
		Routable: modelRoutable(reg, current, cat),
	})
	isFallback := func(id string) bool {
		p, ok := reg.Get(id)
		if !ok {
			t.Fatalf("no provider %s", id)
		}
		_, is := p.(*route.Provider)
		return is
	}
	return cat, r, isFallback
}

const dedicatedCatalog = `{
 "bellu":{"id":"bellu","name":"Bellu","npm":"@ai-sdk/openai-compatible","api":"http://x/v1","env":["BELLU_X"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "xai":{"id":"xai","name":"xAI","npm":"@ai-sdk/xai","env":["XAI_API_KEY"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "azure":{"id":"azure","name":"Azure","npm":"@ai-sdk/azure","env":["AZURE_API_KEY"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "github-copilot":{"id":"github-copilot","name":"Copilot","npm":"@ai-sdk/openai-compatible","api":"http://x/v1","models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "ollama":{"id":"ollama","name":"Ollama","npm":"@ai-sdk/openai-compatible","api":"http://x/v1","models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "amazon-bedrock":{"id":"amazon-bedrock","name":"Bedrock","npm":"@ai-sdk/amazon-bedrock","models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "openrouter":{"id":"openrouter","name":"OpenRouter","npm":"@openrouter/ai-sdk-provider","models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "sap-ai-core":{"id":"sap-ai-core","name":"SAP","npm":"@jerome-benoit/sap-ai-provider","env":["SAP_KEY"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "gitlab":{"id":"gitlab","name":"GitLab","npm":"gitlab-ai-provider","env":["GITLAB_TOKEN"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}},
 "groq":{"id":"groq","name":"Groq","npm":"@ai-sdk/groq","api":"http://x/v1","env":["GROQ_API_KEY"],"models":{"m":{"id":"m","name":"M","limit":{"context":8000,"output":1000}}}}
}`

// Requirement 2.9: dedicated providers keep their adapter; the fallback serves the rest.
func TestDedicatedProvidersWinOverFallback(t *testing.T) {
	cfg := &coreconfig.Config{
		Providers: map[string]coreconfig.Provider{},
		Endpoints: &coreconfig.Endpoints{Inference: "http://127.0.0.1:1/v1"},
	}
	_, _, isFallback := registryFixture(t, dedicatedCatalog, cfg, nil)
	for _, id := range []string{"bellu", "xai", "azure", "github-copilot", "ollama", "amazon-bedrock", "openrouter"} {
		if isFallback(id) {
			t.Errorf("%s is served by the fallback, want the dedicated provider", id)
		}
	}
	if !isFallback("groq") {
		t.Error("groq must be served by the fallback")
	}
}

// Requirement 2.12: SAP and GitLab have no adapter, even with a key set.
func TestSAPAndGitLabNotUsable(t *testing.T) {
	cfg := &coreconfig.Config{Providers: map[string]coreconfig.Provider{}}
	_, r, _ := registryFixture(t, dedicatedCatalog, cfg, map[string]string{"SAP_KEY": "k", "GITLAB_TOKEN": "k", "GROQ_API_KEY": "k"})
	for _, id := range []string{"sap-ai-core", "gitlab"} {
		if r.Usable(id) {
			t.Errorf("%s must not be usable", id)
		}
	}
	if !r.Usable("groq") {
		t.Error("groq with a key must be usable")
	}
}

// Requirement 2.10/2.11: a Custom_Provider lists the model ids it declares.
func TestCustomProviderListsDeclaredModels(t *testing.T) {
	cfg := &coreconfig.Config{Providers: map[string]coreconfig.Provider{
		"acme": {
			Endpoint: "http://127.0.0.1:1/v1", Env: []string{"ACME_KEY"},
			Models: map[string]coreconfig.ModelOverride{"fast": {}, "slow": {}},
		},
	}}
	cat, _, _ := registryFixture(t, dedicatedCatalog, cfg, map[string]string{"ACME_KEY": "k"})
	got := map[string]bool{}
	for _, m := range cat.Models(cfg.Providers) {
		if m.ProviderID == "acme" {
			got[m.ID] = true
		}
	}
	if len(got) != 2 || !got["fast"] || !got["slow"] {
		t.Fatalf("acme models = %v", got)
	}
}
