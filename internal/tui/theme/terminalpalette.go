package theme

import (
	"errors"
	"fmt"
	"math"
)

// TerminalThemeName is the name of the theme derived from the terminal colors
// (Requirement 21.102).
const TerminalThemeName = "Terminal"

// MinTextContrast is the WCAG contrast ratio the derived text tokens need
// against surface-base (Requirement 21.104).
const MinTextContrast = 4.5

// Palette indexes of the ANSI colors the derived theme uses.
const (
	paletteRed    = 1
	paletteGreen  = 2
	paletteYellow = 3
	paletteBlue   = 4
)

// PrimaryHex is the Bellu primary color. The derived theme keeps it.
const PrimaryHex = "#FF4A23"

// ErrLowContrast reports a terminal foreground that is too close to its
// background to read.
var ErrLowContrast = errors.New("theme: terminal text contrast is below 4.5")

// luminance is the WCAG relative luminance of c.
func luminance(c RGB) float64 {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// Contrast returns the WCAG contrast ratio of two colors, from 1 to 21.
func Contrast(a, b RGB) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Mix returns pct percent of c mixed into base (0 gives base, 100 gives c).
func Mix(c, base RGB, pct int) RGB {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	m := func(f, b uint8) uint8 {
		return uint8((int(f)*pct + int(b)*(100-pct) + 50) / 100)
	}
	return RGB{m(c.R, base.R), m(c.G, base.G), m(c.B, base.B)}
}

// DeriveTerminal builds the Terminal theme from the terminal's answers
// (Requirement 21.103): surface-base from the background, text-base and
// text-strong from the foreground, error, success, warning and info from the
// palette red, green, yellow and blue, diffAdd and diffDelete from green and
// red mixed 20 percent into the background, primary fixed. The theme holds the
// Bellu tokens for every other token and for the mode the terminal does not
// use. The error wraps ErrLowContrast when a text token cannot be read.
func DeriveTerminal(palette [16]RGB, fg, bg RGB) (*Theme, error) {
	base, err := Bellu()
	if err != nil {
		return nil, err
	}
	if c := Contrast(fg, bg); c < MinTextContrast {
		return nil, fmt.Errorf("%w (%.1f)", ErrLowContrast, c)
	}
	primary, _ := ParseHex(PrimaryHex)
	mode := BackgroundMode(bg)
	t := &Theme{Name: TerminalThemeName, ID: "terminal", Tokens: map[Mode]map[Token]RGB{}}
	for m, toks := range base.Tokens {
		cp := make(map[Token]RGB, len(toks))
		for k, v := range toks {
			cp[k] = v
		}
		t.Tokens[m] = cp
	}
	d := t.Tokens[mode]
	d[SurfaceBase] = bg
	d["text-base"] = fg
	d["text-strong"] = fg
	d["error"] = palette[paletteRed]
	d["success"] = palette[paletteGreen]
	d["warning"] = palette[paletteYellow]
	d["info"] = palette[paletteBlue]
	d["diffAdd"] = Mix(palette[paletteGreen], bg, 20)
	d["diffDelete"] = Mix(palette[paletteRed], bg, 20)
	d["primary"] = RGB{primary.r, primary.g, primary.b}
	return t, nil
}

// FromTerminal derives the Terminal theme; ok is false when the terminal text
// is below the contrast limit, so the caller uses the Bellu palette that
// matches the background (Requirement 21.104).
func FromTerminal(palette [16]RGB, fg, bg RGB) (th *Theme, ok bool) {
	th, err := DeriveTerminal(palette, fg, bg)
	return th, err == nil
}

// HexRGB parses #rgb or #rrggbb into an opaque color.
func HexRGB(s string) (RGB, bool) {
	c, err := ParseHex(s)
	if err != nil {
		return RGB{}, false
	}
	return RGB{c.r, c.g, c.b}, true
}
