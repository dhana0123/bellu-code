package migrate

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

// Feature: bellu-code-clean-rebuild, Property 5: Legacy env overlay
// **Validates: Requirements 2.7, 19.4, 19.5, 19.6**
func TestPropertyLegacyEnvOverlay(t *testing.T) {
	table := legacynames.EnvNames()
	var legacyNames []string
	targetSet := map[string]bool{}
	for l, b := range table {
		legacyNames = append(legacyNames, l)
		targetSet[b] = true
	}
	sort.Strings(legacyNames)
	var targets []string
	for b := range targetSet {
		targets = append(targets, b)
	}
	sort.Strings(targets)
	all := append(append([]string{}, legacyNames...), targets...)

	rapid.Check(t, func(t *rapid.T) {
		env := map[string]string{}
		for _, n := range all {
			// Empty counts as unset, so draw empty often.
			env[n] = rapid.SampledFrom([]string{"", "", "a", "b", "c d"}).Draw(t, n)
		}
		getenv := func(n string) string { return env[n] }
		before := append([]string(nil), os.Environ()...)
		snapshot := map[string]string{}
		for k, v := range env {
			snapshot[k] = v
		}

		o := BuildEnvOverlay(getenv)
		wrapped := o.Wrap(getenv)

		setLegacy := 0
		for _, bellu := range targets {
			// Independent oracle: legacy names for this target, priority first.
			var cands []string
			for _, l := range legacyNames {
				if table[l] == bellu {
					cands = append(cands, l)
				}
			}
			sort.SliceStable(cands, func(i, j int) bool {
				return strings.Contains(cands[i], "SERVER_PASSWORD") && !strings.Contains(cands[j], "SERVER_PASSWORD")
			})
			want := env[bellu]
			if want == "" {
				for _, l := range cands {
					if env[l] != "" {
						want = env[l]
						break
					}
				}
			}
			if got := wrapped(bellu); got != want {
				t.Fatalf("%s: effective %q, want %q", bellu, got, want)
			}
			if env[bellu] != "" {
				if _, ok := o.Get(bellu); ok {
					t.Fatalf("%s: non-empty Bellu value must not be overlaid", bellu)
				}
			}
		}
		for _, l := range legacyNames {
			if env[l] != "" {
				setLegacy++
			}
		}

		// One warning per set legacy variable, each naming that variable.
		if len(o.Warnings) != setLegacy {
			t.Fatalf("warnings = %d, want %d: %v", len(o.Warnings), setLegacy, o.Warnings)
		}
		for _, l := range legacyNames {
			n := 0
			for _, w := range o.Warnings {
				if strings.HasPrefix(w, "environment variable "+l+" ") {
					n++
				}
			}
			want := 0
			if env[l] != "" {
				want = 1
			}
			if n != want {
				t.Fatalf("%s mentioned in %d warnings, want %d", l, n, want)
			}
		}

		// Deterministic, and nothing mutated.
		if again := BuildEnvOverlay(getenv); !reflect.DeepEqual(o, again) {
			t.Fatalf("overlay not deterministic")
		}
		if !reflect.DeepEqual(env, snapshot) {
			t.Fatalf("input environment was modified")
		}
		if !reflect.DeepEqual(before, os.Environ()) {
			t.Fatalf("process environment was modified")
		}
	})
}
