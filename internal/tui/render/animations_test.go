package render

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

var sgrRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestSpinnerFrameIsStillWhileAnimationsAreOff(t *testing.T) {
	SetAnimations(false)
	defer SetAnimations(true)
	for _, d := range []time.Duration{0, SpinnerInterval, 7 * SpinnerInterval, -time.Second} {
		if got := SpinnerFrame(d); got != StillGlyph {
			t.Fatalf("SpinnerFrame(%v) = %q, want %q", d, got, StillGlyph)
		}
	}
}

func TestSpinnerFrameMovesWhileAnimationsAreOn(t *testing.T) {
	SetAnimations(true)
	if SpinnerFrame(0) == SpinnerFrame(SpinnerInterval) {
		t.Fatal("the spinner must move")
	}
	if SpinnerFrame(0) != SpinnerFrame(time.Duration(len(SpinnerFrames))*SpinnerInterval) {
		t.Fatal("the spinner must repeat")
	}
	if SpinnerFrame(-time.Second) != SpinnerFrames[0] {
		t.Fatal("a negative time shows the first frame")
	}
}

func TestShimmerTextKeepsTextAndWidthAndMovesBand(t *testing.T) {
	SetAnimations(true)
	from, to := theme.RGB{R: 10, G: 10, B: 10}, theme.RGB{R: 250, G: 250, B: 250}
	const text = "Loading sessions…"
	a := ShimmerText(text, 0, from, to)
	b := ShimmerText(text, ShimmerPeriod/2, from, to)
	if sgrRE.ReplaceAllString(a, "") != text || Width(a) != Width(text) {
		t.Fatalf("text changed: %q", a)
	}
	if a == b {
		t.Fatal("the band must move between 0 and half a period")
	}
	if ShimmerText(text, ShimmerPeriod, from, to) != a {
		t.Fatal("the shimmer must repeat after 1200 ms")
	}
	if !strings.HasSuffix(a, "\x1b[0m") {
		t.Fatal("the style must be closed")
	}
}

func TestShimmerTextIsFinalColorWhileAnimationsAreOff(t *testing.T) {
	SetAnimations(false)
	defer SetAnimations(true)
	from, to := theme.RGB{R: 10, G: 20, B: 30}, theme.RGB{R: 250, G: 250, B: 250}
	want := FG(10, 20, 30) + "installing" + "\x1b[0m"
	for _, d := range []time.Duration{0, 300 * time.Millisecond, ShimmerPeriod / 2} {
		if got := ShimmerText("installing", d, from, to); got != want {
			t.Fatalf("at %v: %q, want %q", d, got, want)
		}
	}
	if ShimmerText("", 0, from, to) != "" {
		t.Fatal("empty stays empty")
	}
}
