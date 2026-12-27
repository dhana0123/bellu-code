package home_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 8: whitespace-only prompt creates no session
//
// **Validates: Requirements 3.2, 3.5, 3.9**
func TestHLWhitespacePromptCreatesNoSession(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		ws := rapid.SliceOfN(rapid.SampledFrom([]rune{' ', '\u00a0', '\u3000'}), 1, 12).Draw(rt, "ws")
		f := &fakeAPI{}
		h, _ := rig(t, f, 80, 24)
		typeText(h, string(ws))
		h.Send(press("enter"))
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.created != 0 || len(f.prompts) != 0 {
			rt.Fatalf("created=%d prompts=%v for %q", f.created, f.prompts, string(ws))
		}
	})
}
