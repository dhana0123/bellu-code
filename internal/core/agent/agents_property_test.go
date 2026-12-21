package agent

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// Feature: bellu-agent-parity, Property 11: Built-in subagent tool sets
//
// **Validates: Requirements 6.1, 6.2**
func TestParityProperty11BuiltinSubagentToolSets(t *testing.T) {
	cfg := config.Config{}
	g, _ := Resolve(cfg, General)
	e, _ := Resolve(cfg, Explore)
	candidates := append(append([]string{}, DefaultTools...), "srv_a", "srv_b", "mcp_lookup")
	exploreSet := []string{"shell", "read", "list", "glob", "grep", "webfetch", "websearch", "findings", "sbom", "graph"}
	rapid.Check(t, func(t *rapid.T) {
		pool := rapid.SliceOf(rapid.SampledFrom(candidates)).Draw(t, "available")
		var unique []string
		for _, n := range pool {
			if !slices.Contains(unique, n) {
				unique = append(unique, n)
			}
		}
		var wantG, wantE []string
		for _, n := range unique {
			if n != "subagent" && n != "question" {
				wantG = append(wantG, n)
			}
			if slices.Contains(exploreSet, n) {
				wantE = append(wantE, n)
			}
		}
		if got := g.EnabledTools(pool); !slices.Equal(got, wantG) {
			t.Fatalf("general = %v, want %v", got, wantG)
		}
		if got := e.EnabledTools(pool); !slices.Equal(got, wantE) {
			t.Fatalf("explore = %v, want %v", got, wantE)
		}
	})
}
