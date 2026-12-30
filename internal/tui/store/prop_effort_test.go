package store

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func efIndex(l string) int {
	for i, s := range EffortScale {
		if s == l {
			return i
		}
	}
	return -1
}

func efAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Feature: bellu-code-tui, Property 22: Effort fallback picks the nearest supported level
// **Validates: Requirements 6.14**
func TestPropEffortFallbackNearest(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		supported := rapid.SliceOfNDistinct(rapid.SampledFrom(EffortScale), 0, len(EffortScale), func(s string) string { return s }).Draw(rt, "supported")
		current := rapid.SampledFrom(EffortScale).Draw(rt, "current")
		got := NearestEffort(supported, current)

		if len(supported) == 0 {
			if got.Level != current || got.Changed || got.Notice != "" {
				rt.Fatalf("empty supported set must keep current: %+v", got)
			}
			return
		}
		if efIndex(current) >= 0 && indexOf(supported, current) >= 0 {
			if got.Level != current || got.Changed {
				rt.Fatalf("supported current must be kept: %+v", got)
			}
			return
		}
		cur := efIndex(current)
		best, bestDist := -1, 0
		for _, s := range supported {
			i := efIndex(s)
			d := efAbs(i - cur)
			if best < 0 || d < bestDist || (d == bestDist && i < best) {
				best, bestDist = i, d
			}
		}
		want := EffortScale[best]
		if got.Level != want || !got.Changed {
			rt.Fatalf("supported=%v current=%s: got %+v want %s", supported, current, got, want)
		}
		if !strings.Contains(got.Notice, current) || !strings.Contains(got.Notice, want) {
			rt.Fatalf("notice must name old and new: %q", got.Notice)
		}
	})
}
