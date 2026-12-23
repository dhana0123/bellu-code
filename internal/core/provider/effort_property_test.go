package provider_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var validEfforts = []string{"off", "low", "medium", "high"}

// nearEffort draws strings close to a valid effort: case variants, padding,
// truncations and extensions, so the property probes the accept boundary.
func nearEffort() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		s := rapid.SampledFrom(validEfforts).Draw(t, "base")
		switch rapid.IntRange(0, 4).Draw(t, "mutation") {
		case 0:
			return strings.ToUpper(s)
		case 1:
			i := rapid.IntRange(0, len(s)-1).Draw(t, "upperAt")
			return s[:i] + strings.ToUpper(s[i:i+1]) + s[i+1:]
		case 2:
			pad := rapid.SampledFrom([]string{" ", "\t", "\n", "\x00"}).Draw(t, "pad")
			if rapid.Bool().Draw(t, "front") {
				return pad + s
			}
			return s + pad
		case 3:
			return s[:rapid.IntRange(0, len(s)-1).Draw(t, "cut")]
		default:
			return s + rapid.StringN(1, 4, -1).Draw(t, "suffix")
		}
	})
}

// Feature: reasoning-timeline-parity, Property 1: Effort parsing accepts exactly four values
//
// **Validates: Requirements 2.4**
func TestPropertyParseEffortAcceptsExactlyFour(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(
			rapid.SampledFrom(validEfforts),
			nearEffort(),
			rapid.Just(""),
			rapid.String(),
		).Draw(t, "s")

		want := false
		for _, v := range validEfforts {
			if s == v {
				want = true
			}
		}

		e, ok := provider.ParseEffort(s)
		if ok != want {
			t.Fatalf("ParseEffort(%q) ok = %v, want %v", s, ok, want)
		}
		if ok && string(e) != s {
			t.Fatalf("ParseEffort(%q) = %q, want the input back", s, e)
		}
		if !ok && e != provider.EffortNone {
			t.Fatalf("ParseEffort(%q) rejected but returned %q, want EffortNone", s, e)
		}
	})
}
