package render

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

var animationsOff atomic.Bool

// SetAnimations turns animation on or off for the process (`tui.animations`,
// Requirement 21.122). While off, SpinnerFrame returns StillGlyph.
func SetAnimations(on bool) { animationsOff.Store(!on) }

// Animations reports whether animation is on. It is on by default.
func Animations() bool { return !animationsOff.Load() }

// ShimmerText draws s with a bright band that crosses it from left to right
// once every ShimmerPeriod, each cluster colored by blending from toward to
// with ShimmerIntensity (Requirement 22.42). While animations are off it draws
// the whole text in from, the final color, at once (Requirement 22.45). The
// result holds the same text and the same width as s.
func ShimmerText(s string, elapsed time.Duration, from, to theme.RGB) string {
	if s == "" {
		return s
	}
	if !Animations() {
		return FG(from.R, from.G, from.B) + s + "\x1b[0m"
	}
	n := Width(s)
	var b strings.Builder
	x := 0
	for _, sg := range segments(s) {
		if sg.esc {
			continue // the band owns the color of the text
		}
		c := Blend(from, to, ShimmerIntensity(elapsed, x, n))
		b.WriteString(FG(c.R, c.G, c.B))
		b.WriteString(sg.text)
		x += sg.width
	}
	b.WriteString("\x1b[0m")
	return b.String()
}
