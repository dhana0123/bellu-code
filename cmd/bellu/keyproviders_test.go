package main

import (
	"path/filepath"
	"testing"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
)

// xai is usable with a key from XAI_API_KEY; azure needs a key and its
// endpoint, and follows endpoint changes of the live config.
func TestKeyProvidersUsable(t *testing.T) {
	cfg := coreconfig.Config{Providers: map[string]coreconfig.Provider{}}
	current := func() coreconfig.Config { return cfg }
	env := map[string]string{"XAI_API_KEY": "xk", "MY_AZURE": "ak"}
	creds := credential.Open(filepath.Join(t.TempDir(), "creds"))
	creds.SetEnv(keyEnv(current, nil), func(k string) string { return env[k] })

	reg, err := newProviders(current, creds, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := modelpick.New(modelpick.Inputs{Config: current, Providers: reg, Credentials: creds})
	if !r.Usable("xai") {
		t.Fatal("xai with XAI_API_KEY must be usable")
	}
	if r.Usable("azure") {
		t.Fatal("azure without key or endpoint must not be usable")
	}

	cfg = coreconfig.Config{Providers: map[string]coreconfig.Provider{
		"azure": {Endpoint: "https://r.openai.azure.com", Env: []string{"MY_AZURE"}},
	}}
	if !r.Usable("azure") {
		t.Fatal("azure with endpoint and key from providers.azure.env must be usable")
	}
	cfg.Providers["azure"] = coreconfig.Provider{Env: []string{"MY_AZURE"}}
	if r.Usable("azure") {
		t.Fatal("azure must stop being usable when the endpoint is removed")
	}
}

func TestKeyEnvOrderAndDedup(t *testing.T) {
	cfg := coreconfig.Config{Providers: map[string]coreconfig.Provider{"xai": {Env: []string{"A", "XAI_API_KEY"}}}}
	f := keyEnv(func() coreconfig.Config { return cfg }, func(id string) []string { return []string{"XAI_API_KEY", "CAT"} })
	got := f("xai")
	want := []string{"A", "XAI_API_KEY", "CAT"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}
