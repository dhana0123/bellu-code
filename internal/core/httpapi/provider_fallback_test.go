package httpapi

import (
	"context"
	"iter"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// keyedStub is a provider that needs credentials and is served only by the
// registry fallback.
type keyedStub struct{ id string }

func (s keyedStub) ID() string             { return s.id }
func (s keyedStub) NeedsCredentials() bool { return true }
func (s keyedStub) Stream(context.Context, provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		yield(provider.Finish{Reason: provider.FinishStop}, nil)
	}
}

// TestFallbackOnlyProvider: a provider served only by the registry fallback
// is accepted by prompts and listed with correct flags; unknown ids stay
// rejected (Requirement 2.6).
func TestFallbackOnlyProvider(t *testing.T) {
	e := newEnv(t)
	cat, err := catalog.New(catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e.core.d.Catalog = cat
	// Stand-ins for providers that models.dev lists but no adapter registers.
	cat.SetLive("deepseek", "DeepSeek", []catalog.Model{{ID: "m", Name: "M"}})
	cat.SetLive("groq", "Groq", []catalog.Model{{ID: "m", Name: "M"}})
	e.core.d.Providers.SetFallback(func(id string) (provider.Provider, bool) {
		if id == "deepseek" || id == "groq" {
			return keyedStub{id: id}, true
		}
		return nil, false
	})
	if err := e.core.d.Credentials.Set("deepseek", credential.Credential{Type: credential.TypeKey, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	sid := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`)).ID
	prompt := func(pid string) int {
		return e.do("POST", "/api/session/"+sid+"/prompt",
			`{"text":"hi","model":{"provider_id":"`+pid+`","model_id":"m"}}`).Code
	}
	// A session created on a fallback-only model is accepted and keeps it.
	rec := e.do("POST", "/api/session", `{"model":{"provider_id":"deepseek","model_id":"m"}}`)
	if rec.Code != 201 {
		t.Fatalf("create session on fallback provider: %d %s", rec.Code, rec.Body.String())
	}
	if s := decode[SessionInfo](t, rec); s.Model == nil || s.Model.ProviderID != "deepseek" {
		t.Fatalf("session model = %+v", s.Model)
	}
	if code := prompt("deepseek"); code != 202 {
		t.Fatalf("fallback provider with credentials: %d", code)
	}
	if code := prompt("nonesuch"); code != 400 {
		t.Fatalf("unknown provider: %d", code)
	}
	if code := prompt("groq"); code == 202 || code == 400 || code == 404 {
		t.Fatalf("fallback provider without credentials should be an auth error, got %d", code)
	}

	list := decode[DataList[ProviderEntry]](t, e.do("GET", "/api/provider", ""))
	got := map[string]ProviderEntry{}
	for _, p := range list.Data {
		got[p.ID] = p
	}
	if d, ok := got["deepseek"]; !ok || !d.HasCredentials || !d.Usable {
		t.Fatalf("deepseek entry = %+v (listed %v)", d, ok)
	}
	if g, ok := got["groq"]; !ok || g.HasCredentials || g.Usable {
		t.Fatalf("groq entry = %+v (listed %v)", g, ok)
	}
}
