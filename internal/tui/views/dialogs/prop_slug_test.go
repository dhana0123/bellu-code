package dialogs

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 72: Worktree names are slugs
// **Validates: Requirements 21.77**
func TestPropWorktreeNamesAreSlugs(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		in := rapid.OneOf(
			rapid.String(),
			rapid.StringOf(rapid.SampledFrom([]rune("aZ09 -_!./Ünï\u212a\u0661"))),
		).Draw(rt, "input")
		s := Slug(in)
		for _, r := range s {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				rt.Fatalf("Slug(%q) = %q has character %q", in, s, r)
			}
		}
		if strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-") || strings.Contains(s, "--") {
			rt.Fatalf("Slug(%q) = %q has a bad hyphen", in, s)
		}
		if again := Slug(s); again != s {
			rt.Fatalf("Slug not idempotent: %q -> %q -> %q", in, s, again)
		}
		seed := rapid.Uint64().Draw(rt, "seed")
		name := WorktreeBranch(in, rand.New(rand.NewPCG(seed, 1)))
		if name == "" {
			rt.Fatalf("WorktreeBranch(%q) is empty", in)
		}
		if Slug(name) != name {
			rt.Fatalf("WorktreeBranch(%q) = %q is not a slug", in, name)
		}
	})
}
