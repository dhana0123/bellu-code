package store

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 28: Empty question answers are rejected
// **Validates: Requirements 8.9**
func TestPropAnswerEmptyRejected(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		options := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,6}`), 0, 6, func(s string) string { return s }).Draw(rt, "options")
		var selected []string
		for _, o := range options {
			if rapid.Bool().Draw(rt, "pick") {
				selected = append(selected, o)
			}
		}
		ws := rapid.StringOfN(rapid.SampledFrom([]rune{' ', '\t', '\n', '\r', '\u00a0', '\u2003'}), 0, 8, -1).Draw(rt, "ws")
		text := ws
		if rapid.Bool().Draw(rt, "hasContent") {
			text = ws + rapid.StringMatching(`[A-Za-z0-9]{1,5}`).Draw(rt, "content") + ws
		}
		blank := true
		for _, r := range text {
			if r >= '0' && r < 0x80 { // ASCII alphanumerics are the only content runes drawn
				blank = false
			}
		}
		err := ValidateAnswer(selected, text)
		wantReject := len(selected) == 0 && blank
		if wantReject {
			if !errors.Is(err, ErrAnswerRequired) {
				rt.Fatalf("ValidateAnswer(%v, %q) = %v, want ErrAnswerRequired", selected, text, err)
			}
		} else if err != nil {
			rt.Fatalf("ValidateAnswer(%v, %q) = %v, want nil", selected, text, err)
		}
	})
}
