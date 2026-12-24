package provider_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var parseValidEfforts = []string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max"}

func parseIsValid(s string) bool {
	for _, v := range parseValidEfforts {
		if s == v {
			return true
		}
	}
	return false
}

// parseCandidate mixes arbitrary strings, exact valid values and near-misses.
func parseCandidate() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		if rapid.IntRange(0, 3).Draw(t, "kind") == 0 {
			return rapid.String().Draw(t, "random")
		}
		s := rapid.SampledFrom(parseValidEfforts).Draw(t, "base")
		switch rapid.IntRange(0, 5).Draw(t, "mutation") {
		case 0:
			return s
		case 1:
			return strings.ToUpper(s)
		case 2:
			i := rapid.IntRange(0, len(s)-1).Draw(t, "at")
			return s[:i] + strings.ToUpper(s[i:i+1]) + s[i+1:]
		case 3:
			pad := rapid.SampledFrom([]string{" ", "\t", "\n", "\x00"}).Draw(t, "pad")
			if rapid.Bool().Draw(t, "front") {
				return pad + s
			}
			return s + pad
		case 4:
			return s[:rapid.IntRange(0, len(s)-1).Draw(t, "cut")]
		default:
			return s + rapid.StringN(1, 4, -1).Draw(t, "suffix")
		}
	})
}

// Feature: adaptive-model-layer, Property 9: Effort parsing accepts exactly the defined values
//
// **Validates: Requirements 5.1**
func TestPropertyParseEffortAcceptsExactlyDefinedValues(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := parseCandidate().Draw(t, "input")
		e, ok := provider.ParseEffort(s)
		if ok != parseIsValid(s) {
			t.Fatalf("ParseEffort(%q) ok=%v, want %v", s, ok, parseIsValid(s))
		}
		if ok && string(e) != s {
			t.Fatalf("round trip: ParseEffort(%q) = %q", s, e)
		}
	})
}
