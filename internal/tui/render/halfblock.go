package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
)

// Decode reads a PNG, JPEG or GIF image (the first frame of a GIF) with the
// standard library decoders.
func Decode(data []byte) (image.Image, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty image")
	}
	var (
		img image.Image
		err error
	)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG")):
		img, err = png.Decode(bytes.NewReader(data))
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		img, err = jpeg.Decode(bytes.NewReader(data))
	case bytes.HasPrefix(data, []byte("GIF8")):
		img, err = gif.Decode(bytes.NewReader(data))
	default:
		err = fmt.Errorf("unsupported image format")
	}
	if err != nil {
		return nil, err
	}
	return img, nil
}

// FitBox returns the size in cells of an iw x ih pixel image scaled to fit a
// w x h cell box. A cell is one pixel wide and two pixels tall (one half
// block), so the pixel box is w x 2h. The aspect ratio is kept, the result is
// at least 1x1 and never larger than the box. The image is scaled up as well
// as down.
func FitBox(iw, ih, w, h int) (cols, rows int) {
	if iw <= 0 || ih <= 0 || w <= 0 || h <= 0 {
		return 0, 0
	}
	ph := 2 * h
	// Compare iw/w with ih/ph without floating point.
	if iw*ph >= ih*w { // width limits
		cols = w
		rows = (ih*w + iw - 1) / iw // pixel rows, rounded up
	} else {
		rows = ph
		cols = (iw*ph + ih - 1) / ih
	}
	if cols < 1 {
		cols = 1
	}
	if cols > w {
		cols = w
	}
	if rows < 1 {
		rows = 1
	}
	rows = (rows + 1) / 2 // pixel rows to cell rows
	if rows > h {
		rows = h
	}
	return cols, rows
}

// HalfBlock renders img into at most h lines of at most w cells, one "▀" per
// cell: its foreground is the upper pixel and its background the lower one,
// both as 24-bit colors. Pixels are chosen with nearest neighbor sampling and
// transparent pixels are composited over black. The aspect ratio is kept.
// Every line ends with a reset sequence. A nil or empty image gives no lines.
func HalfBlock(img image.Image, w, h int) []string {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	cols, rows := FitBox(b.Dx(), b.Dy(), w, h)
	if cols == 0 || rows == 0 {
		return nil
	}
	src := image.NewNRGBA(b)
	draw.Draw(src, b, img, b.Min, draw.Src)
	pw, ph := cols, rows*2
	sample := func(x, y int) color.RGBA {
		sx := b.Min.X + x*b.Dx()/pw
		sy := b.Min.Y + y*b.Dy()/ph
		if sy >= b.Max.Y {
			sy = b.Max.Y - 1
		}
		c := src.NRGBAAt(sx, sy)
		a := uint32(c.A)
		return color.RGBA{R: uint8(uint32(c.R) * a / 255), G: uint8(uint32(c.G) * a / 255), B: uint8(uint32(c.B) * a / 255), A: 255}
	}
	out := make([]string, 0, rows)
	var sb strings.Builder
	for r := 0; r < rows; r++ {
		sb.Reset()
		for x := 0; x < cols; x++ {
			top, bot := sample(x, 2*r), sample(x, 2*r+1)
			sb.WriteString("\x1b[38;2;")
			sb.WriteString(strconv.Itoa(int(top.R)) + ";" + strconv.Itoa(int(top.G)) + ";" + strconv.Itoa(int(top.B)))
			sb.WriteString(";48;2;")
			sb.WriteString(strconv.Itoa(int(bot.R)) + ";" + strconv.Itoa(int(bot.G)) + ";" + strconv.Itoa(int(bot.B)))
			sb.WriteString("m▀")
		}
		sb.WriteString("\x1b[0m")
		out = append(out, sb.String())
	}
	return out
}

// ImageFallback is the text shown instead of a picture when colors are
// disabled (NO_COLOR) or the image cannot be decoded: "[image name WxH]".
// iw and ih of zero omit the size.
func ImageFallback(name string, iw, ih int) string {
	if name == "" {
		name = "image"
	}
	s := "[image " + name
	if iw > 0 && ih > 0 {
		s += " " + strconv.Itoa(iw) + "x" + strconv.Itoa(ih)
	}
	return s + "]"
}
