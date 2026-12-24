package modelpick

import (
	"context"
	"errors"
	"iter"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// stub is a provider that never streams.
type stub struct {
	id      string
	keyless bool
}

func (s stub) ID() string             { return s.id }
func (s stub) NeedsCredentials() bool { return !s.keyless }
func (s stub) Stream(context.Context, provider.Request) iter.Seq2[provider.Part, error] {
	return func(func(provider.Part, error) bool) {}
}

type creds map[string]bool

func (c creds) HasCredentials(id string) bool { return c[id] }

func model(pid, mid, released string) catalog.Model {
	return catalog.Model{ProviderID: pid, ID: mid, Name: mid, ReleaseDate: released}
}

type fixture struct {
	cfg     config.Config
	creds   creds
	active  map[string]bool
	models  []catalog.Model
	keyless []string
	keyed   []string
}

func (f fixture) resolver(t *testing.T) *Resolver {
	t.Helper()
	reg := provider.NewRegistry()
	for _, id := range f.keyed {
		if err := reg.Register(stub{id: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range f.keyless {
		if err := reg.Register(stub{id: id, keyless: true}); err != nil {
			t.Fatal(err)
		}
	}
	in := Inputs{
		Config:      func() config.Config { return f.cfg },
		Providers:   reg,
		Credentials: f.creds,
		Models:      func(config.Config) []catalog.Model { return f.models },
	}
	if f.active != nil {
		in.Active = func(id string) bool { return f.active[id] }
	}
	return New(in)
}

func TestDefaultUsesConfigModel(t *testing.T) {
	r := fixture{
		cfg:    config.Config{Model: "anthropic/claude-haiku-4-5"},
		creds:  creds{"anthropic": true, "openai": true},
		keyed:  []string{"anthropic", "openai"},
		models: []catalog.Model{model("anthropic", "claude-haiku-4-5", "2025-10-15"), model("openai", "gpt-6", "2026-01-01")},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "anthropic/claude-haiku-4-5" || c.Source != SourceConfig {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaultSkipsDisabledConfigModel(t *testing.T) {
	dis := model("anthropic", "old", "2024-01-01")
	dis.Disabled = true
	r := fixture{
		cfg:    config.Config{Model: "anthropic/old"},
		creds:  creds{"anthropic": true},
		keyed:  []string{"anthropic"},
		models: []catalog.Model{dis, model("anthropic", "new", "2025-01-01")},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "anthropic/new" || c.Source != SourceFallback {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaultConfigModelWithoutCredentialsFallsBack(t *testing.T) {
	r := fixture{
		cfg:    config.Config{Model: "anthropic/claude-sonnet-4-5"},
		creds:  creds{"openai": true},
		keyed:  []string{"anthropic", "openai"},
		models: []catalog.Model{model("anthropic", "claude-sonnet-4-5", "2025-09-29"), model("openai", "gpt-5", "2025-08-07")},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "openai/gpt-5" {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaultPicksNewestRelease(t *testing.T) {
	r := fixture{
		creds: creds{"anthropic": true, "google": true},
		keyed: []string{"anthropic", "google", "openai"}, // openai has no key
		models: []catalog.Model{
			model("anthropic", "claude-sonnet-4-5", "2025-09-29"),
			model("anthropic", "claude-haiku-4-5", "2025-10-15"),
			model("google", "gemini-2.5-pro", "2025-06-17"),
			model("openai", "gpt-9", "2027-01-01"),
		},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "anthropic/claude-haiku-4-5" {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaultTieBreakAndUnknownDateLast(t *testing.T) {
	r := fixture{
		creds: creds{"openai": true, "anthropic": true},
		keyed: []string{"openai", "anthropic"},
		models: []catalog.Model{
			model("openai", "gpt-5-mini", "2025-08-07"),
			model("openai", "gpt-5", "2025-08-07"),
			model("anthropic", "undated", ""),
		},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "openai/gpt-5" {
		t.Fatalf("got %+v", c)
	}
}

func TestDefaultSkipsNonTextModels(t *testing.T) {
	img := model("openai", "image-1", "2026-01-01")
	img.Capabilities.Output = []string{"image"}
	r := fixture{
		creds:  creds{"openai": true},
		keyed:  []string{"openai"},
		models: []catalog.Model{img, model("openai", "gpt-5", "2025-08-07")},
	}.resolver(t)
	c, err := r.Default()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref() != "openai/gpt-5" {
		t.Fatalf("got %+v", c)
	}
}

func TestKeylessProviderNeedsActivation(t *testing.T) {
	f := fixture{
		keyless: []string{"ollama"},
		active:  map[string]bool{"ollama": false},
		models:  []catalog.Model{model("ollama", "llama", "2025-01-01")},
	}
	if _, err := f.resolver(t).Default(); !errors.Is(err, ErrNoModel) {
		t.Fatalf("inactive keyless provider: err = %v", err)
	}
	f.active["ollama"] = true
	c, err := f.resolver(t).Default()
	if err != nil || c.Ref() != "ollama/llama" {
		t.Fatalf("active keyless provider: %+v %v", c, err)
	}
}

func TestPreferredFreeOnlyWhenAllFreeHosted(t *testing.T) {
	saved := PreferredFree
	PreferredFree = []string{"pick-me"}
	t.Cleanup(func() { PreferredFree = saved })

	free := fixture{
		keyless: []string{HostedID},
		models:  []catalog.Model{model(HostedID, "newest-free", "2026-02-01"), model(HostedID, "pick-me", "2025-01-01")},
	}
	c, err := free.resolver(t).Default()
	if err != nil || c.ModelID != "pick-me" {
		t.Fatalf("free only: %+v %v", c, err)
	}

	paid := model(HostedID, "paid", "2024-01-01")
	paid.Cost.Input = 1
	free.models = append(free.models, paid)
	c, err = free.resolver(t).Default()
	if err != nil || c.ModelID != "newest-free" {
		t.Fatalf("with a paid model: %+v %v", c, err)
	}
}

func TestNoUsableProvider(t *testing.T) {
	r := fixture{keyed: []string{"anthropic"}, models: []catalog.Model{model("anthropic", "x", "2025-01-01")}}.resolver(t)
	if _, err := r.Default(); !errors.Is(err, ErrNoModel) {
		t.Fatalf("err = %v", err)
	}
	if _, err := r.Turn(nil, ""); !errors.Is(err, ErrNoModel) {
		t.Fatalf("turn err = %v", err)
	}
}

func TestTurnPrecedence(t *testing.T) {
	r := fixture{
		creds: creds{"anthropic": true, "openai": true},
		keyed: []string{"anthropic", "openai"},
		models: []catalog.Model{
			model("anthropic", "claude-haiku-4-5", "2025-10-15"),
			model("openai", "gpt-5", "2025-08-07"),
		},
	}.resolver(t)

	c, err := r.Turn(&session.ModelRef{ProviderID: "openai", ModelID: "gpt-5"}, "anthropic/claude-haiku-4-5")
	if err != nil || c.Ref() != "openai/gpt-5" || c.Source != SourceSession {
		t.Fatalf("session model: %+v %v", c, err)
	}
	c, err = r.Turn(nil, "openai/gpt-5")
	if err != nil || c.Ref() != "openai/gpt-5" || c.Source != SourceAgent {
		t.Fatalf("agent model: %+v %v", c, err)
	}
	// An unusable agent model falls back to the default.
	c, err = r.Turn(nil, "google/gemini")
	if err != nil || c.Ref() != "anthropic/claude-haiku-4-5" || c.Source != SourceFallback {
		t.Fatalf("agent fallback: %+v %v", c, err)
	}
}

func TestTurnSessionModelUnavailable(t *testing.T) {
	r := fixture{
		creds:  creds{"openai": true},
		keyed:  []string{"anthropic", "openai"},
		models: []catalog.Model{model("openai", "gpt-5", "2025-08-07")},
	}.resolver(t)
	_, err := r.Turn(&session.ModelRef{ProviderID: "anthropic", ModelID: "claude-sonnet-4-5"}, "")
	var un *ErrUnavailable
	if !errors.As(err, &un) || un.ProviderID != "anthropic" {
		t.Fatalf("err = %v", err)
	}
	if un.Error() != "Model unavailable: anthropic/claude-sonnet-4-5" {
		t.Fatalf("message = %q", un.Error())
	}
}

func TestModelMissingFromCatalogIsAllowed(t *testing.T) {
	r := fixture{
		cfg:   config.Config{Model: "anthropic/claude-opus-9"},
		creds: creds{"anthropic": true},
		keyed: []string{"anthropic"},
	}.resolver(t)
	c, err := r.Default()
	if err != nil || c.Ref() != "anthropic/claude-opus-9" || c.Name != "claude-opus-9" {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestPricesFromCatalog(t *testing.T) {
	m := model("openai", "gpt-x", "")
	m.Cost = catalog.Cost{Input: 1.25, Output: 10, CacheRead: 0.125}
	r := fixture{models: []catalog.Model{m}}.resolver(t)
	p, ok := r.Prices("openai", "gpt-x")
	if !ok || p.Input != 1.25 || p.Output != 10 || p.CacheRead != 0.125 || p.CacheWrite != 0 {
		t.Fatalf("prices = %+v %v", p, ok)
	}
	if _, ok := r.Prices("openai", "missing"); ok {
		t.Fatal("unknown model has prices")
	}
}

func TestSupportsReasoningFromCatalog(t *testing.T) {
	think := model("anthropic", "claude-think", "")
	think.Capabilities.Reasoning = true
	plain := model("openai", "gpt-plain", "")
	r := fixture{models: []catalog.Model{think, plain}}.resolver(t)
	if !r.SupportsReasoning("anthropic", "claude-think") {
		t.Fatal("reasoning model not reported as capable")
	}
	if r.SupportsReasoning("openai", "gpt-plain") {
		t.Fatal("plain model reported as capable")
	}
	if r.SupportsReasoning("openai", "missing") {
		t.Fatal("unknown model reported as capable")
	}
}

// setup is a keyed provider that also needs a setting (provider.Configured).
type setup struct {
	stub
	ready bool
}

func (s setup) Configured() bool { return s.ready }

// A provider that is not configured is not usable, even with a credential.
func TestUsableNeedsConfigured(t *testing.T) {
	reg := provider.NewRegistry()
	for _, p := range []provider.Provider{setup{stub{id: "azure"}, false}, setup{stub{id: "ready"}, true}} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	r := New(Inputs{Providers: reg, Credentials: creds{"azure": true, "ready": true}})
	if r.Usable("azure") || !r.Usable("ready") {
		t.Fatalf("azure %v ready %v", r.Usable("azure"), r.Usable("ready"))
	}
}

func TestInfoFromCatalog(t *testing.T) {
	m := model("openai", "gpt-x", "2026-01-01")
	m.Family, m.Limit = "gpt", catalog.Limit{Context: 1000, Output: 100}
	m.Capabilities.Reasoning, m.MaxTokensField = true, "max_completion_tokens"
	r := fixture{models: []catalog.Model{m}}.resolver(t)
	got := r.Info("openai", "gpt-x")
	if got == nil || got.Family != "gpt" || got.ContextLimit != 1000 || got.OutputLimit != 100 ||
		!got.Reasoning || got.MaxTokensField != "max_completion_tokens" || got.Package != variant.PkgOpenAI || got.Supports != nil {
		t.Fatalf("info = %+v", got)
	}
	if r.Info("openai", "nope") != nil {
		t.Fatal("unlisted model must give nil Info")
	}
}

func TestUsableFalseWhenNoModelRoutable(t *testing.T) {
	f := fixture{
		creds:  creds{"a": true, "b": true},
		keyed:  []string{"a", "b"},
		models: []catalog.Model{model("a", "m1", "2025-01-01"), model("b", "m2", "2025-01-02"), model("b", "m3", "2025-01-03")},
	}
	r := f.resolver(t)
	r.in.Routable = func(pid, mid string) bool { return pid == "b" && mid == "m2" }
	if r.Usable("a") {
		t.Fatal("a has only unroutable models")
	}
	if !r.Usable("b") {
		t.Fatal("b has a routable model")
	}
	c, err := r.Turn(&session.ModelRef{ProviderID: "b", ModelID: "m3"}, "")
	if err == nil {
		t.Fatalf("unroutable model must not be available, got %v", c)
	}
	d, err := r.Default()
	if err != nil || d.Ref() != "b/m2" {
		t.Fatalf("default %v %v", d, err)
	}
}
