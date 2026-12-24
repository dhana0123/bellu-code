package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
)

// The Bellu config of a run allows read (OpenCode runs with --auto; an
// unanswered ask stalled the first offline run after one read call), points
// the provider at the proxy and reads the models.dev catalog like OpenCode.
func TestBelluConfig(t *testing.T) {
	b, err := json.Marshal(BelluConfig("groq", "http://127.0.0.1:1/bellu"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg coreconfig.Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatalf("config does not decode: %v", err)
	}
	if got := cfg.Providers["groq"].Endpoint; got != "http://127.0.0.1:1/bellu" {
		t.Fatalf("endpoint = %q", got)
	}
	if got := cfg.Permissions["read"].Action; got != coreconfig.ActionAllow {
		t.Fatalf("read permission = %q", got)
	}
	if cfg.Endpoints == nil || cfg.Endpoints.Catalog != ModelsDevURL {
		t.Fatalf("catalog = %+v", cfg.Endpoints)
	}
}

func TestParseCasesEffort(t *testing.T) {
	cs, err := ParseCases("deepseek/deepseek-v4-pro#high, groq/openai/gpt-oss-120b")
	if err != nil {
		t.Fatal(err)
	}
	want := []Case{{Provider: "deepseek", Model: "deepseek-v4-pro", Effort: "high"}, {Provider: "groq", Model: "openai/gpt-oss-120b"}}
	if len(cs) != 2 || cs[0] != want[0] || cs[1] != want[1] {
		t.Fatalf("got %+v", cs)
	}
	if cs[0].String() != "deepseek/deepseek-v4-pro#high" || cs[0].EffortOr("medium") != "high" || cs[1].EffortOr("medium") != "medium" {
		t.Fatalf("String/EffortOr: %s %s %s", cs[0], cs[0].EffortOr("medium"), cs[1].EffortOr("medium"))
	}
}

// Both sides run at the same named effort; off has no common OpenCode variant.
func TestOracleVariant(t *testing.T) {
	for in, want := range map[string]string{"": "", "off": "", "none": "", "medium": "medium", "high": "high"} {
		if got := OracleVariant(in); got != want {
			t.Fatalf("OracleVariant(%q) = %q, want %q", in, got, want)
		}
	}
	args := Oracle{}.oracleArgs(OracleInput{ProviderID: "p", ModelID: "m", Variant: "high"}, "/h")
	if n := len(args); n < 2 || args[n-2] != "--variant" || args[n-1] != "high" {
		t.Fatalf("args = %v", args)
	}
}

// The run waits for the models.dev catalog: it is ready once a provider that
// only models.dev lists (deepseek) has models.
func TestWaitCatalog(t *testing.T) {
	var loaded atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		models := `[]`
		if loaded.Load() && r.URL.Path == "/api/model" && r.URL.Query().Get("provider") == "deepseek" {
			models = `[{"provider_id":"deepseek","model_id":"deepseek-v4-pro"}]`
		}
		_, _ = w.Write([]byte(`{"data":` + models + `}`))
	}))
	defer srv.Close()
	c := &belluClient{base: srv.URL, http: srv.Client()}
	if err := c.waitCatalog(context.Background(), 600*time.Millisecond); err == nil {
		t.Fatal("waitCatalog returned before the catalog loaded")
	}
	loaded.Store(true)
	if err := c.waitCatalog(context.Background(), 2*time.Second); err != nil {
		t.Fatal(err)
	}
}
