package theme

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// qBrute returns the palette index nearest to c among the first n entries,
// choosing the lowest index on equal distance.
func qBrute(c RGB, n int) int {
	best, bestD := 0, -1
	for i := 0; i < n; i++ {
		if d := dist2(c, PaletteColor(i)); bestD < 0 || d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// qInput draws an arbitrary RGB, an exact palette color, or the midpoint of
// two palette colors (a likely tie).
func qInput(t *rapid.T, n int) RGB {
	switch rapid.IntRange(0, 2).Draw(t, "kind") {
	case 0:
		return RGB{
			rapid.Uint8().Draw(t, "r"),
			rapid.Uint8().Draw(t, "g"),
			rapid.Uint8().Draw(t, "b"),
		}
	case 1:
		return PaletteColor(rapid.IntRange(0, n-1).Draw(t, "i"))
	}
	a := PaletteColor(rapid.IntRange(0, n-1).Draw(t, "a"))
	b := PaletteColor(rapid.IntRange(0, n-1).Draw(t, "b"))
	mid := func(x, y uint8) uint8 { return uint8((int(x) + int(y)) / 2) }
	return RGB{mid(a.R, b.R), mid(a.G, b.G), mid(a.B, b.B)}
}

// Feature: bellu-code-tui, Property 4: Depth quantization picks the nearest color, ties to the lower index
// Validates: Requirements 2.8
func TestPropQuantizeNearestTiesLower(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		depth := rapid.SampledFrom([]Depth{Color256, Color16}).Draw(t, "depth")
		n := int(depth)
		c := qInput(t, n)

		got, idx := Quantize(c, depth)
		want := qBrute(c, n)
		if idx != want {
			t.Fatalf("Quantize(%v, %d) index = %d, want %d (dist %d vs %d)",
				c, depth, idx, want, dist2(c, PaletteColor(idx)), dist2(c, PaletteColor(want)))
		}
		if got != PaletteColor(want) {
			t.Fatalf("Quantize(%v, %d) color = %v, want %v", c, depth, got, PaletteColor(want))
		}
	})
}
