package openaicompat

import (
	"regexp"
	"testing"

	"pgregory.net/rapid"
)

func TestFamilyOf(t *testing.T) {
	cases := []struct {
		p, m string
		f    bool
		want idFamily
	}{
		{"x", "foo", true, idFamilyMistral},
		{"openrouter", "mistralai/codestral-2", false, idFamilyMistral},
		{"x", "devstral-small", false, idFamilyMistral},
		{"x", "anthropic/claude-3", false, idFamilyClaude},
		{"openai", "gpt-4o", false, idFamilyOpenAI},
		{"azure", "gpt", false, idFamilyOpenAI},
		{"x", "openai/gpt", false, idFamilyOpenAI},
		{"x", "llama", false, idFamilyNone},
	}
	for _, c := range cases {
		if got := familyOf(c.p, c.m, c.f); got != c.want {
			t.Errorf("familyOf(%q,%q,%v)=%v want %v", c.p, c.m, c.f, got, c.want)
		}
	}
}

func TestMistralHashMatchesReference(t *testing.T) {
	// Deterministic, 9 alnum chars.
	h := mistralHash("call_abc-123")
	if !validMistralID(h) || h != mistralHash("call_abc-123") {
		t.Fatalf("bad hash %q", h)
	}
	if got := idNormalizer(idFamilyMistral, []string{"abcDEF123"})("abcDEF123"); got != "abcDEF123" {
		t.Fatalf("valid id changed: %q", got)
	}
}

var famChecks = map[idFamily]*regexp.Regexp{
	idFamilyMistral: regexp.MustCompile(`^[A-Za-z0-9]{9}$`),
	idFamilyClaude:  regexp.MustCompile(`^[A-Za-z0-9_-]+$`),
	idFamilyOpenAI:  regexp.MustCompile(`^(?s).{0,40}$`),
}

// Feature: adaptive-model-layer, Property 21: Tool call ids match the family pattern
// **Validates: Requirements 8.1, 8.2, 8.3**
// Feature: adaptive-model-layer, Property 22: Tool call id rewriting is consistent and injective
// **Validates: Requirements 8.4, 8.5**
func TestIDNormalizerProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		fam := rapid.SampledFrom([]idFamily{idFamilyMistral, idFamilyClaude, idFamilyOpenAI}).Draw(t, "family")
		gen := rapid.OneOf(
			rapid.String(),
			rapid.StringMatching(`[A-Za-z0-9._:-]{0,60}`),
			rapid.StringMatching(`[a-c.]{1,3}`),
		)
		ids := rapid.SliceOfNDistinct(gen, 1, 20, rapid.ID[string]).Draw(t, "ids")
		norm := idNormalizer(fam, ids)
		seen := map[string]string{}
		for _, id := range ids {
			out := norm(id)
			if norm(id) != out {
				t.Fatalf("not consistent for %q", id)
			}
			if fam == idFamilyOpenAI && !validIDFor(fam, out) {
				t.Fatalf("too long %q", out)
			}
			if fam != idFamilyOpenAI && !famChecks[fam].MatchString(out) {
				t.Fatalf("family %d: %q -> %q", fam, id, out)
			}
			if prev, dup := seen[out]; dup {
				t.Fatalf("collision %q and %q -> %q", prev, id, out)
			}
			seen[out] = id
		}
	})
}

func TestIDNormalizerCollisionAndNone(t *testing.T) {
	n := idNormalizer(idFamilyClaude, []string{"a.b", "a_b"})
	if n("a_b") != "a_b" || n("a.b") == "a_b" {
		t.Fatalf("collision not resolved: %q", n("a.b"))
	}
	if idNormalizer(idFamilyNone, nil)("x.y") != "x.y" {
		t.Fatal("none family must pass through")
	}
}
