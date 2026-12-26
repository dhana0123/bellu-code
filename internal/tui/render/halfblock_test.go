package render

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func solid(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestHalfBlockColorsAndSize(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.NRGBA{255, 0, 0, 255})
	img.Set(0, 1, color.NRGBA{0, 0, 255, 255})
	img.Set(1, 0, color.NRGBA{0, 255, 0, 255})
	img.Set(1, 1, color.NRGBA{0, 255, 0, 255})
	lines := HalfBlock(img, 2, 1)
	if len(lines) != 1 {
		t.Fatalf("lines=%d", len(lines))
	}
	if !strings.Contains(lines[0], "38;2;255;0;0;48;2;0;0;255m▀") {
		t.Fatalf("first cell wrong: %q", lines[0])
	}
	if Width(lines[0]) != 2 {
		t.Fatalf("width=%d", Width(lines[0]))
	}
}

func TestHalfBlockTransparentOverBlack(t *testing.T) {
	lines := HalfBlock(solid(1, 2, color.NRGBA{200, 200, 200, 0}), 1, 1)
	if !strings.Contains(lines[0], "38;2;0;0;0;48;2;0;0;0m") {
		t.Fatalf("got %q", lines[0])
	}
}

func TestHalfBlockNilAndEmpty(t *testing.T) {
	if HalfBlock(nil, 5, 5) != nil || HalfBlock(solid(2, 2, color.White), 0, 5) != nil {
		t.Fatal("expected no lines")
	}
}

func TestDecodeFormats(t *testing.T) {
	src := solid(4, 3, color.NRGBA{10, 20, 30, 255})
	var p, j, g bytes.Buffer
	_ = png.Encode(&p, src)
	_ = jpeg.Encode(&j, src, nil)
	_ = gif.Encode(&g, src, nil)
	for name, b := range map[string][]byte{"png": p.Bytes(), "jpeg": j.Bytes(), "gif": g.Bytes()} {
		img, err := Decode(b)
		if err != nil || img.Bounds().Dx() != 4 || img.Bounds().Dy() != 3 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := Decode([]byte("nope")); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Decode(nil); err == nil {
		t.Fatal("expected error for empty data")
	}
}

func TestImageFallback(t *testing.T) {
	if got := ImageFallback("a.png", 640, 480); got != "[image a.png 640x480]" {
		t.Fatal(got)
	}
	if got := ImageFallback("", 0, 0); got != "[image image]" {
		t.Fatal(got)
	}
}

// Feature: bellu-code-tui, image fit stays in the box and keeps the aspect ratio.
// **Validates: Requirements 20.30**
func TestFitBoxProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		iw := rapid.IntRange(1, 4000).Draw(rt, "iw")
		ih := rapid.IntRange(1, 4000).Draw(rt, "ih")
		w := rapid.IntRange(1, 200).Draw(rt, "w")
		h := rapid.IntRange(1, 80).Draw(rt, "h")
		cols, rows := FitBox(iw, ih, w, h)
		if cols < 1 || rows < 1 || cols > w || rows > h {
			rt.Fatalf("%dx%d in %dx%d -> %dx%d", iw, ih, w, h, cols, rows)
		}
		// One side fills the box (within rounding of one pixel row).
		if cols != w && rows != h && 2*rows < 2*h-1 {
			rt.Fatalf("box not filled: %dx%d in %dx%d -> %dx%d", iw, ih, w, h, cols, rows)
		}
		// Aspect ratio of the result matches the source within rounding.
		if cols > 4 && rows > 2 {
			got := float64(cols) / float64(2*rows)
			want := float64(iw) / float64(ih)
			if got/want > 1.5 || want/got > 1.5 {
				rt.Fatalf("aspect %v vs %v", got, want)
			}
		}
		img := solid(min(iw, 64), min(ih, 64), color.White)
		for _, l := range HalfBlock(img, w, h) {
			if Width(l) > w {
				rt.Fatalf("line wider than box: %d > %d", Width(l), w)
			}
		}
	})
}
