package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// TestProviderEndpointOverridesDedicatedAdapters checks that
// providers.<id>.endpoint sends anthropic, openai, google and openrouter
// requests to that URL, and that a config change applies to the next request.
func TestProviderEndpointOverridesDedicatedAdapters(t *testing.T) {
	var mu sync.Mutex
	paths := map[string][]string{}
	mk := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			paths[name] = append(paths[name], r.URL.Path)
			mu.Unlock()
			http.Error(w, "stop", http.StatusBadRequest)
		}))
		t.Cleanup(s.Close)
		return s
	}
	first, second := mk("first"), mk("second")
	cfg := coreconfig.Config{Providers: map[string]coreconfig.Provider{}}
	for _, id := range []string{"anthropic", "openai", "google", "openrouter"} {
		cfg.Providers[id] = coreconfig.Provider{Endpoint: first.URL + "/" + id}
	}
	current := func() coreconfig.Config { return cfg }
	creds := credential.Open(filepath.Join(t.TempDir(), "creds"))
	for id := range cfg.Providers {
		if err := creds.Set(id, credential.Credential{Type: credential.TypeKey, Key: credential.Secret("k-" + id)}); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := newProviders(current, creds, nil)
	if err != nil {
		t.Fatal(err)
	}
	send := func(id string) {
		p, ok := reg.Get(id)
		if !ok {
			t.Fatalf("no provider %s", id)
		}
		for range p.Stream(context.Background(), provider.Request{Model: "m"}) {
		}
	}
	suffix := map[string]string{"anthropic": "/messages", "openai": "/responses", "google": ":streamGenerateContent", "openrouter": "/chat/completions"}
	check := func(server string, want int) {
		t.Helper()
		for id, sfx := range suffix {
			n := 0
			for _, p := range paths[server] {
				if strings.HasPrefix(p, "/"+id+"/") && strings.Contains(p, sfx) {
					n++
				}
			}
			if n != want {
				t.Errorf("%s on %s: %d requests, want %d (%v)", id, server, n, want, paths[server])
			}
		}
	}
	for id := range suffix {
		send(id)
	}
	check("first", 1)
	for id := range cfg.Providers { // live reload
		cfg.Providers[id] = coreconfig.Provider{Endpoint: second.URL + "/" + id}
	}
	for id := range suffix {
		send(id)
	}
	check("first", 1)
	check("second", 1)
}
