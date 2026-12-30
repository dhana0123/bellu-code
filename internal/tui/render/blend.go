package render

import (
	"math"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// ShimmerPeriod is the time a shimmer band needs to cross a text and repeat.
const ShimmerPeriod = 1200 * time.Millisecond

// FadeDuration is the time a row takes to fade in (Requirement 22.43).
const FadeDuration = 300 * time.Millisecond

// StillGlyph is the glyph CellSpinner returns while animations are off.
const StillGlyph = "▪"

// CellSpinnerFrames are the single-dot braille patterns CellSpinner cycles.
var CellSpinnerFrames = []string{"⠁", "⠂", "⠄", "⡀", "⢀", "⠠", "⠐", "⠈"}

// Blend mixes two colors: f is clamped to [0,1], 0 gives from and 1 gives to.
// Each channel lies between the channels of the two colors. It is pure and does
// not depend on the animation switch.
func Blend(from, to theme.RGB, f float64) theme.RGB {
	if math.IsNaN(f) || f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	ch := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a) + (float64(b)-float64(a))*f))
	}
	return theme.RGB{R: ch(from.R, to.R), G: ch(from.G, to.G), B: ch(from.B, to.B)}
}

// FadeIn is the color of a row elapsed after it appeared, fading from from to
// to over d (FadeDuration when d is not positive). While animations are off it
// returns to at once (Requirement 22.45).
func FadeIn(from, to theme.RGB, elapsed, d time.Duration) theme.RGB {
	if !Animations() {
		return to
	}
	if d <= 0 {
		d = FadeDuration
	}
	if elapsed <= 0 {
		return from
	}
	return Blend(from, to, float64(elapsed)/float64(d))
}

// ShimmerIntensity is the brightness from 0 to 1 of column x of a text n cells
// wide at time t. A band crosses the text from left to right once every
// ShimmerPeriod. While animations are off, or when x is outside the text, it
// returns 0.
func ShimmerIntensity(t time.Duration, x, n int) float64 {
	if !Animations() || n <= 0 || x < 0 || x >= n {
		return 0
	}
	phase := float64(t%ShimmerPeriod) / float64(ShimmerPeriod)
	if t < 0 {
		phase = float64((t%ShimmerPeriod)+ShimmerPeriod) / float64(ShimmerPeriod)
	}
	half := math.Max(3, float64(n)/5) // half width of the band
	center := -half + phase*(float64(n)+2*half)
	v := 1 - math.Abs(float64(x)-center)/half
	return math.Min(1, math.Max(0, v))
}

// CellSpinner returns the glyph of frame for a spinner one cell wide. Negative
// frames count as 0. While animations are off it returns StillGlyph.
func CellSpinner(frame int) string {
	if !Animations() {
		return StillGlyph
	}
	if frame < 0 {
		frame = 0
	}
	return CellSpinnerFrames[frame%len(CellSpinnerFrames)]
}
