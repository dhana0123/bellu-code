package pages

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// svCase randomizes the letter case of s.
func svCase(t *rapid.T, s string) string {
	var b strings.Builder
	for i, r := range s {
		if rapid.Bool().Draw(t, "upper"+string(rune('a'+i))) {
			b.WriteString(strings.ToUpper(string(r)))
		} else {
			b.WriteString(strings.ToLower(string(r)))
		}
	}
	return b.String()
}

// Feature: bellu-code-tui, Property 33: Severity maps to the specified tokens
// **Validates: Requirements 10.9**
func TestSvKnownSeverities(t *testing.T) {
	want := map[string]string{
		"critical": "error", "high": "error", "medium": "warning",
		"low": "info", "info": "info", "informational": "info",
	}
	names := []string{"critical", "high", "medium", "low", "info", "informational"}
	termtest.Check(t, func(t *rapid.T) {
		name := rapid.SampledFrom(names).Draw(t, "name")
		in := svCase(t, name)
		if got := string(SeverityToken(in)); got != want[name] {
			t.Fatalf("SeverityToken(%q) = %q, want %q", in, got, want[name])
		}
	})
}

// Feature: bellu-code-tui, Property 33: Severity maps to the specified tokens
// **Validates: Requirements 10.9**
func TestSvUnknownDefaultsToInfo(t *testing.T) {
	known := map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "info": true, "informational": true}
	termtest.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		if known[strings.ToLower(strings.TrimSpace(s))] {
			t.Skip()
		}
		if got := string(SeverityToken(s)); got != "info" {
			t.Fatalf("SeverityToken(%q) = %q, want documented default info", s, got)
		}
	})
}
