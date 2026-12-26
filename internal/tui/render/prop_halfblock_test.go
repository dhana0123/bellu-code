package render

import (
	"image"
	"math"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 61: Half-block preview fits its box
// **Validates: Requirements 20.53**
func TestHbPropHalfBlockFitsBox(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		iw := rapid.IntRange(1, 200).Draw(t, "iw")
		ih := rapid.IntRange(1, 200).Draw(t, "ih")
		w := rapid.IntRange(1, 80).Draw(t, "w")
		h := rapid.IntRange(1, 40).Draw(t, "h")
		img := image.NewRGBA(image.Rect(0, 0, iw, ih))
		pix := rapid.SliceOfN(rapid.Byte(), len(img.Pix), len(img.Pix)).Draw(t, "pix")
		copy(img.Pix, pix)
		// Keep the RGBA data valid (premultiplied): color <= alpha.
		for i := 0; i < len(img.Pix); i += 4 {
			a := img.Pix[i+3]
			for k := 0; k < 3; k++ {
				if img.Pix[i+k] > a {
					img.Pix[i+k] = a
				}
			}
		}

		lines := HalfBlock(img, w, h)
		cols, rows := FitBox(iw, ih, w, h)

		if len(lines) > h {
			t.Fatalf("%d lines exceed box height %d", len(lines), h)
		}
		if len(lines) != rows {
			t.Fatalf("got %d lines, FitBox says %d rows", len(lines), rows)
		}
		for i, l := range lines {
			if got := Width(l); got > w || got != cols {
				t.Fatalf("line %d width %d, want %d (box %d)", i, got, cols, w)
			}
			if !strings.HasSuffix(l, "\x1b[0m") {
				t.Fatalf("line %d does not end with a reset: %q", i, l)
			}
		}

		// Aspect ratio kept within rounding of one pixel (two for the
		// half-block row pairing).
		pxRows := float64(2 * rows)
		byWidth := math.Abs(pxRows - float64(ih)*float64(cols)/float64(iw))
		byHeight := math.Abs(float64(cols) - float64(iw)*pxRows/float64(ih))
		if byWidth > 2 && byHeight > 1 {
			t.Fatalf("aspect not kept: image %dx%d -> %d cols x %d px rows", iw, ih, cols, 2*rows)
		}
	})
}

// Feature: bellu-code-tui, Property 61: Half-block preview fits its box
// **Validates: Requirements 20.53**
func TestHbPropNilImageNoLines(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		w := rapid.IntRange(1, 80).Draw(t, "w")
		h := rapid.IntRange(1, 40).Draw(t, "h")
		if lines := HalfBlock(nil, w, h); len(lines) != 0 {
			t.Fatalf("nil image gave %d lines", len(lines))
		}
	})
}
