package agent_test

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
)

// Feature: bellu-agent-parity, Property 21: Ceiling formula
//
// **Validates: Requirements 14.1, 14.7**
func TestParityProperty21CeilingFormula(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		w := rapid.IntRange(-10, 2_000_000).Draw(t, "window")
		var s agent.CompactionSettings
		r := -1 // the configured reserve in tokens; -1 for none
		switch rapid.IntRange(0, 2).Draw(t, "reserve") {
		case 1:
			tok := rapid.IntRange(0, 2_500_000).Draw(t, "tokens")
			s.Reserve = &agent.Reserve{Tokens: tok}
			r = tok
		case 2:
			p := float64(rapid.IntRange(1, 150).Draw(t, "percent"))
			s.Reserve = &agent.Reserve{Percent: p}
			r = int(math.Floor(float64(max(w, 0)) * p / 100))
		}
		got := s.Ceiling(w)
		if w <= 0 {
			if !math.IsInf(got, 1) {
				t.Fatalf("Ceiling(%d) = %v, want +Inf", w, got)
			}
			return
		}
		var want int
		if r >= 0 && r < w {
			want = w - r
		} else {
			res := int(math.Floor(0.15 * float64(w)))
			if w >= 32000 && res < 16000 {
				res = 16000
			}
			want = w - res
		}
		if got != float64(want) {
			t.Fatalf("Ceiling(%d) reserve %d = %v, want %d", w, r, got, want)
		}
	})
}
