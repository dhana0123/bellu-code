package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

func TestShimmerMovesWhileAnimatingAndKeepsText(t *testing.T) {
	render.SetAnimations(true)
	p := PainterFor("dark")
	p.NoColor = false
	const text = "⠋ Loading sessions…"
	a, b := p.Shimmer(text, 0, true), p.Shimmer(text, render.ShimmerPeriod/2, true)
	if stripANSI(a) != text || stripANSI(b) != text {
		t.Fatalf("text changed: %q %q", stripANSI(a), stripANSI(b))
	}
	if a == b {
		t.Fatal("the band must move")
	}
	if p.Shimmer(text, render.ShimmerPeriod, true) != a {
		t.Fatal("the band must repeat every 1200 ms")
	}
}

func TestShimmerIsStaticTextWeakWhenAnimationsAreOff(t *testing.T) {
	p := PainterFor("dark")
	p.NoColor = false
	const text = "installing"
	want := p.Paint("text-weak", text)
	if got := p.Shimmer(text, 300*time.Millisecond, false); got != want {
		t.Fatalf("animate=false: %q, want %q", got, want)
	}
	render.SetAnimations(false)
	defer render.SetAnimations(true)
	if got := p.Shimmer(text, 300*time.Millisecond, true); got != want {
		t.Fatalf("animations off: %q, want %q", got, want)
	}
	p.NoColor = true
	render.SetAnimations(true)
	if got := p.Shimmer(text, 300*time.Millisecond, true); got != text {
		t.Fatalf("NO_COLOR: %q", got)
	}
}

func TestSplashLinesStaysStaticAndSplashLinesAtShimmers(t *testing.T) {
	render.SetAnimations(true)
	var s Splash
	s.OnDelay(t0)
	p := PainterFor("dark")
	p.NoColor = false
	static := SplashLines(60, 20, p, &s, "⠋")
	if got := SplashLinesAt(60, 20, p, &s, "⠋", 400*time.Millisecond, false); strings.Join(got, "\n") != strings.Join(static, "\n") {
		t.Fatal("without animate the splash must equal SplashLines")
	}
	moving := SplashLinesAt(60, 20, p, &s, "⠋", 400*time.Millisecond, true)
	if plain(moving) != plain(static) {
		t.Fatal("the shimmer must not change the text or its place")
	}
	if strings.Join(moving, "\n") == strings.Join(static, "\n") {
		t.Fatal("the loading line must carry the shimmer")
	}
}

func TestUpdateInstallingLineShimmersOnlyWithAnimations(t *testing.T) {
	render.SetAnimations(true)
	now := t0
	mk := func(animate bool) *Update {
		u := NewUpdate("1.0.0", "1.1.0", PainterFor("dark"), animate, func() time.Time { return now })
		u.install()
		return u
	}
	still := mk(false)
	a := strings.Join(still.Render(60, 12), "\n")
	now = t0.Add(500 * time.Millisecond)
	if b := strings.Join(still.Render(60, 12), "\n"); a != b {
		t.Fatal("animations off: the installing line must not move")
	}
	now = t0
	u := mk(true)
	f1 := strings.Join(u.Render(60, 12), "\n")
	now = t0.Add(500 * time.Millisecond)
	f2 := strings.Join(u.Render(60, 12), "\n")
	if f1 == f2 {
		t.Fatal("animations on: the installing line must move")
	}
	if !strings.Contains(stripANSI(f2), "installing") {
		t.Fatal("the line text is lost")
	}
}
