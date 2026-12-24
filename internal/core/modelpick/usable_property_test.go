package modelpick

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// Feature: adaptive-model-layer, Property 4: Usability follows routability and credentials
//
// **Validates: Requirements 2.6, 2.8, 3.4**
func TestPropertyUsabilityFollowsRoutabilityAndCredentials(t *testing.T) {
	npms := make([]string, 0, len(route.PACKAGES))
	for k := range route.PACKAGES {
		npms = append(npms, k)
	}
	sort.Strings(npms)
	npms = append(npms, "@nope/unmapped", "left-pad", "")
	base := t.TempDir()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		const pid = "acme"
		count := rapid.IntRange(0, 4).Draw(rt, "models")
		var models []catalog.Model
		anyRoutes, anyKnown := false, false
		for i := 0; i < count; i++ {
			m := catalog.Model{ProviderID: pid, ID: fmt.Sprintf("m%d", i), Route: catalog.RouteFields{
				NPM:   rapid.SampledFrom(npms).Draw(rt, "npm"),
				API:   "http://127.0.0.1:1",
				Shape: rapid.SampledFrom([]string{"", "responses", "completions"}).Draw(rt, "shape"),
			}}
			models = append(models, m)
			if _, ok := route.Resolve(pid, m); ok {
				anyRoutes = true
			}
			if _, ok := route.PACKAGES[m.Route.NPM]; ok {
				anyKnown = true
			}
		}
		stored := rapid.Bool().Draw(rt, "stored")
		envSet := rapid.Bool().Draw(rt, "envSet")
		envVal := rapid.SampledFrom([]string{"", "  ", "k"}).Draw(rt, "envVal")

		store := credential.Open(filepath.Join(base, fmt.Sprint(n)))
		store.SetEnv(func(string) []string { return []string{"ACME_KEY"} }, func(name string) string {
			if envSet && name == "ACME_KEY" {
				return envVal
			}
			return ""
		})
		if stored {
			if err := store.Set(pid, credential.Credential{Type: credential.TypeKey, Key: credential.Secret("s")}); err != nil {
				rt.Fatal(err)
			}
		}
		hasCred := stored || (envSet && envVal == "k")

		reg := provider.NewRegistry()
		reg.SetFallback(route.Factory(route.Config{
			Models: func(id string) []catalog.Model {
				if id != pid {
					return nil
				}
				return models
			},
		}))
		r := New(Inputs{
			Providers:   reg,
			Credentials: store,
			Models:      func(config.Config) []catalog.Model { return models },
			Routable: func(p, mid string) bool {
				for _, m := range models {
					if m.ProviderID == p && m.ID == mid {
						_, ok := route.Resolve(p, m)
						return ok
					}
				}
				return false
			},
		})
		got := r.Usable(pid)
		if want := anyRoutes && hasCred; got != want {
			rt.Fatalf("Usable=%v want %v (routes=%v cred=%v)", got, want, anyRoutes, hasCred)
		}
		if !anyKnown && got {
			rt.Fatalf("provider with only unknown packages must not be usable")
		}
	})
}
