package render

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func drawRGB(t *rapid.T, name string) theme.RGB {
	return theme.RGB{
		R: rapid.Uint8().Draw(t, name+"r"), G: rapid.Uint8().Draw(t, name+"g"), B: rapid.Uint8().Draw(t, name+"b"),
	}
}

func between(a, b, x uint8) bool { return x >= min(a, b) && x <= max(a, b) }

// Feature: bellu-code-tui, Property 94: Shimmer and fade stay in range and stop when animations are off
// **Validates: Requirements 22.42, 22.43, 22.44, 22.45**
func TestBlendPropBlendStaysBetween(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		a, b := drawRGB(t, "a"), drawRGB(t, "b")
		f := rapid.Float64Range(0, 1).Draw(t, "f")
		c := Blend(a, b, f)
		if !between(a.R, b.R, c.R) || !between(a.G, b.G, c.G) || !between(a.B, b.B, c.B) {
			t.Fatalf("%v not between %v and %v", c, a, b)
		}
		if Blend(a, b, 0) != a || Blend(a, b, 1) != b {
			t.Fatal("ends")
		}
	})
}

func TestBlendPropShimmerInRangeAndPeriodic(t *testing.T) {
	SetAnimations(true)
	termtest.Check(t, func(t *rapid.T) {
		d := time.Duration(rapid.Int64Range(0, 1e10).Draw(t, "t"))
		n := rapid.IntRange(1, 200).Draw(t, "n")
		x := rapid.IntRange(0, n-1).Draw(t, "x")
		v := ShimmerIntensity(d, x, n)
		if v < 0 || v > 1 {
			t.Fatalf("intensity %v", v)
		}
		if w := ShimmerIntensity(d+ShimmerPeriod, x, n); w != v {
			t.Fatalf("not periodic: %v %v", v, w)
		}
	})
}

func TestBlendMotionStopsWhenAnimationsAreOff(t *testing.T) {
	SetAnimations(false)
	defer SetAnimations(true)
	a, b := theme.RGB{R: 1}, theme.RGB{R: 200}
	if FadeIn(a, b, 10*time.Millisecond, FadeDuration) != b {
		t.Fatal("fade")
	}
	if ShimmerIntensity(300*time.Millisecond, 3, 10) != 0 {
		t.Fatal("shimmer")
	}
	if CellSpinner(3) != "▪" {
		t.Fatal("spinner")
	}
}

func TestBlendMotionWhileAnimationsAreOn(t *testing.T) {
	SetAnimations(true)
	a, b := theme.RGB{}, theme.RGB{R: 100, G: 100, B: 100}
	if FadeIn(a, b, 0, FadeDuration) != a || FadeIn(a, b, FadeDuration, FadeDuration) != b {
		t.Fatal("fade ends")
	}
	if mid := FadeIn(a, b, FadeDuration/2, FadeDuration); mid.R != 50 {
		t.Fatalf("mid %v", mid)
	}
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		seen[CellSpinner(i)] = true
	}
	if len(seen) != 8 || CellSpinner(8) != CellSpinner(0) || CellSpinner(-1) != CellSpinner(0) {
		t.Fatalf("frames %v", seen)
	}
	peak := 0.0
	for x := 0; x < 20; x++ {
		peak = max(peak, ShimmerIntensity(600*time.Millisecond, x, 20))
	}
	if peak <= 0.5 {
		t.Fatalf("band never bright: %v", peak)
	}
}
