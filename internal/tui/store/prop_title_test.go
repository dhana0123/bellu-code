package store

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 29: Session titles are validated after trimming
// **Validates: Requirements 9.5, 9.6**
func TestPropTitleValidation(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		pad := rapid.StringOf(rapid.SampledFrom([]rune{' ', '\t', '\n', '\r', '\u00a0', '\u3000'}))
		// Core starts and ends with a non-space rune; inner runes are arbitrary.
		visible := rapid.Custom(func(rt *rapid.T) rune {
			r := rapid.Rune().Draw(rt, "r")
			if unicode.IsSpace(r) {
				return 'x'
			}
			return r
		})
		n := rapid.IntRange(0, 400).Draw(rt, "n")
		var core []rune
		for i := 0; i < n; i++ {
			r := visible.Draw(rt, "c")
			if i > 0 && i < n-1 && rapid.IntRange(0, 4).Draw(rt, "sp") == 0 {
				r = ' '
			}
			core = append(core, r)
		}
		want := string(core)
		raw := pad.Draw(rt, "lead") + want + pad.Draw(rt, "trail")

		got, err := ValidateTitle(raw)
		count := utf8.RuneCountInString(strings.TrimSpace(raw))
		if count >= 1 && count <= 200 {
			if err != nil || got != want {
				rt.Fatalf("len %d: got %q err %v, want %q accepted", count, got, err, want)
			}
		} else if err == nil {
			rt.Fatalf("len %d: accepted %q, want rejection", count, got)
		}
	})
}
