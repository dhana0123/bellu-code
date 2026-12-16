package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/scanners/sbomstore"
)

func parityEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestParityHookInertWithoutFake(t *testing.T) {
	for _, v := range []string{"", "real", "FAKE"} {
		if h := parityFromEnv(parityEnv(map[string]string{parityProviderEnv: v, parityScriptEnv: "x"})); h != nil {
			t.Fatalf("hook active for %q", v)
		}
	}
	var h *parityHook // nil is a no-op everywhere
	reg := provider.NewRegistry()
	if err := h.registerProvider(reg); err != nil || len(reg.IDs()) != 0 {
		t.Fatalf("nil hook registered a provider: %v %v", err, reg.IDs())
	}
	set := false
	if err := h.defaultModel(func(string) string { return "" }, func(k, v string) error { set = true; return nil }); err != nil || set {
		t.Fatal("nil hook set the model")
	}
	if err := h.seed(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestParityHookRegistersProviderAndSeeds(t *testing.T) {
	fx, _ := filepath.Abs("../../testdata/fixtures")
	h := parityFromEnv(parityEnv(map[string]string{
		parityProviderEnv: "fake",
		parityScriptEnv:   filepath.Join(fx, "provider", "one-tool-call.json"),
		paritySeedEnv:     filepath.Join(fx, "seed"),
	}))
	if h == nil {
		t.Fatal("hook inactive")
	}
	reg := provider.NewRegistry()
	if err := h.registerProvider(reg); err != nil {
		t.Fatal(err)
	}
	if p, ok := reg.Get("fake"); !ok || p.NeedsCredentials() {
		t.Fatal("fake provider not registered")
	}
	model := ""
	if err := h.defaultModel(func(string) string { return "" }, func(k, v string) error { model = k + "=" + v; return nil }); err != nil || model != "BELLU_MODEL=fake/fake" {
		t.Fatalf("model %q %v", model, err)
	}

	get, lookup := envOf("")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	if w == nil {
		t.Fatal("findings unavailable")
	}
	defer w.release()
	defer w.stop()
	for i := 0; i < 2; i++ { // repeated seeding keeps one copy
		if err := h.seed(context.Background(), w); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(w.roots.List()); n != 1 {
		t.Fatalf("roots = %d", n)
	}
	sums, err := sbomstore.New(w.db).List(context.Background())
	if err != nil || len(sums) != 1 || sums[0].PackageCount != 1 {
		t.Fatalf("sbom %v %v", sums, err)
	}
	if f, _, err := w.store.Get(context.Background(), "seed-finding-1"); err != nil || f.Severity != findings.SevHigh {
		t.Fatalf("seed finding: %+v %v", f, err)
	}
}

func TestParityHookMissingFilesFail(t *testing.T) {
	h := &parityHook{script: filepath.Join(t.TempDir(), "none.json"), seedDir: ""}
	if err := h.registerProvider(provider.NewRegistry()); err == nil {
		t.Fatal("missing script accepted")
	}
	get, lookup := envOf("")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	defer w.release()
	defer w.stop()
	if err := h.seed(context.Background(), w); err == nil {
		t.Fatal("missing seed dir accepted")
	}
}
