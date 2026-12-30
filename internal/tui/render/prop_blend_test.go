package render

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 94: Shimmer and fade stay in range and stop when animations are off
// **Validates: Requirements 22.42, 22.43, 22.44, 22.45**
func TestPropAnimationsOffGiveFinalState(t *testing.T) {
	SetAnimations(false)
	defer SetAnimations(true)
	termtest.Check(t, func(t *rapid.T) {
		from, to := drawRGB(t, "from"), drawRGB(t, "to")
		d := time.Duration(rapid.Int64Range(-1e9, 1e10).Draw(t, "t"))
		n := rapid.IntRange(1, 200).Draw(t, "n")
		x := rapid.IntRange(0, n-1).Draw(t, "x")
		s := rapid.StringMatching(`[a-z ]{1,20}`).Draw(t, "text")
		if v := ShimmerIntensity(d, x, n); v != 0 {
			t.Fatalf("shimmer intensity %v while off", v)
		}
		if got := FadeIn(from, to, d, FadeDuration); got != to {
			t.Fatalf("fade %v, want the final color %v", got, to)
		}
		if want := FG(from.R, from.G, from.B) + s + "\x1b[0m"; ShimmerText(s, d, from, to) != want {
			t.Fatalf("shimmer text is not the final color: %q", ShimmerText(s, d, from, to))
		}
		if got := CellSpinner(rapid.Int().Draw(t, "frame")); got != "▪" {
			t.Fatalf("spinner %q", got)
		}
	})
}

// Feature: bellu-code-tui, Property 94 (shimmer text): the drawn text keeps its characters and width
// **Validates: Requirements 22.42, 22.44**
func TestPropShimmerTextKeepsTextAndWidth(t *testing.T) {
	SetAnimations(true)
	termtest.Check(t, func(t *rapid.T) {
		from, to := drawRGB(t, "from"), drawRGB(t, "to")
		d := time.Duration(rapid.Int64Range(0, 1e10).Draw(t, "t"))
		s := rapid.StringMatching(`[a-z 界]{1,30}`).Draw(t, "text")
		out := ShimmerText(s, d, from, to)
		if Width(out) != Width(s) {
			t.Fatalf("width %d, want %d", Width(out), Width(s))
		}
		if got := ShimmerText(s, d+ShimmerPeriod, from, to); got != out {
			t.Fatalf("not periodic")
		}
	})
}

// Feature: bellu-code-tui, Property 94 (fade): the fade moves from the first color to the second
// **Validates: Requirements 22.43, 22.44**
func TestPropFadeStaysBetweenAndEnds(t *testing.T) {
	SetAnimations(true)
	termtest.Check(t, func(t *rapid.T) {
		from, to := drawRGB(t, "from"), drawRGB(t, "to")
		e := time.Duration(rapid.Int64Range(-1e9, 1e9).Draw(t, "elapsed"))
		c := FadeIn(from, to, e, FadeDuration)
		if !between(from.R, to.R, c.R) || !between(from.G, to.G, c.G) || !between(from.B, to.B, c.B) {
			t.Fatalf("%v not between %v and %v", c, from, to)
		}
		if FadeIn(from, to, 0, FadeDuration) != from || FadeIn(from, to, FadeDuration, FadeDuration) != to {
			t.Fatal("fade ends")
		}
	})
}
