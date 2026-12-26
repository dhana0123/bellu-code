package theme

import "fmt"

// Depth is a terminal color depth.
type Depth int

const (
	Truecolor Depth = 24
	Color256  Depth = 256
	Color16   Depth = 16
)

// Valid reports whether d is a known depth.
func (d Depth) Valid() bool { return d == Truecolor || d == Color256 || d == Color16 }

// xterm's standard RGB values for palette indices 0-15.
var ansi16 = [16]RGB{
	{0x00, 0x00, 0x00}, {0x80, 0x00, 0x00}, {0x00, 0x80, 0x00}, {0x80, 0x80, 0x00},
	{0x00, 0x00, 0x80}, {0x80, 0x00, 0x80}, {0x00, 0x80, 0x80}, {0xc0, 0xc0, 0xc0},
	{0x80, 0x80, 0x80}, {0xff, 0x00, 0x00}, {0x00, 0xff, 0x00}, {0xff, 0xff, 0x00},
	{0x00, 0x00, 0xff}, {0xff, 0x00, 0xff}, {0x00, 0xff, 0xff}, {0xff, 0xff, 0xff},
}

var cubeLevels = [6]uint8{0, 95, 135, 175, 215, 255}

// xterm256 holds the xterm RGB value of every index 0-255.
var xterm256 = buildXterm256()

func buildXterm256() [256]RGB {
	var p [256]RGB
	copy(p[:16], ansi16[:])
	for i := 0; i < 216; i++ {
		p[16+i] = RGB{cubeLevels[i/36], cubeLevels[(i/6)%6], cubeLevels[i%6]}
	}
	for i := 0; i < 24; i++ {
		v := uint8(8 + 10*i)
		p[232+i] = RGB{v, v, v}
	}
	return p
}

// PaletteColor returns the xterm RGB value of palette index i in a 256 or 16
// color palette.
func PaletteColor(i int) RGB { return xterm256[i&0xff] }

func dist2(a, b RGB) int {
	dr, dg, db := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
	return dr*dr + dg*dg + db*db
}

// Quantize returns the palette color nearest to c at depth d, measured by
// squared Euclidean RGB distance, and its palette index. Equal distances go to
// the lower index. At Truecolor it returns c and index -1.
func Quantize(c RGB, d Depth) (RGB, int) {
	n := 0
	switch d {
	case Color256:
		n = 256
	case Color16:
		n = 16
	default:
		return c, -1
	}
	best, bestD := 0, -1
	for i := 0; i < n; i++ {
		if dd := dist2(c, xterm256[i]); bestD < 0 || dd < bestD {
			best, bestD = i, dd
		}
	}
	return xterm256[best], best
}

// ColorAt returns the token color for a mode, reduced to depth d.
func (t *Theme) ColorAt(m Mode, tok Token, d Depth) (RGB, error) {
	c, err := t.Color(m, tok)
	if err != nil {
		return RGB{}, err
	}
	q, _ := Quantize(c, d)
	return q, nil
}

// fgSGR returns the SGR parameter string that sets the foreground to c at depth d.
func fgSGR(c RGB, d Depth) string {
	q, idx := Quantize(c, d)
	switch d {
	case Color256:
		return fmt.Sprintf("38;5;%d", idx)
	case Color16:
		if idx < 8 {
			return fmt.Sprintf("%d", 30+idx)
		}
		return fmt.Sprintf("%d", 90+idx-8)
	}
	return fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B)
}
