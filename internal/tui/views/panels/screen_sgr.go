package panels

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Colors and attributes of terminal cells (Requirement 21.17). A cell keeps the
// color it was written with as the program gave it (default, palette index or
// 24-bit value); the mapping to Bellu_Theme tokens happens when the screen is
// drawn, so a theme change recolors the whole screen.

type colorKind uint8

const (
	colDefault colorKind = iota
	colIndex             // palette index 0-255
	colRGB               // 24-bit value in v as 0xRRGGBB
)

type color struct {
	kind colorKind
	v    uint32
}

// attr is a set of SGR attributes.
type attr uint8

const (
	atBold attr = 1 << iota
	atDim
	atItalic
	atUnderline
	atReverse
)

// pen is the style the next written cell gets.
type pen struct {
	fg, bg color
	at     attr
}

type cell struct {
	ch     rune
	fg, bg color
	at     attr
}

var blankCell = cell{ch: ' '}

// blankCellPen is a blank cell that keeps the background of the pen, as erase
// sequences do.
func (s *screen) blankCellPen() cell {
	c := blankCell
	c.bg = s.pen.bg
	return c
}

// plain reports whether the cell draws nothing but its character.
func (c cell) plain() bool { return c.fg.kind == colDefault && c.bg.kind == colDefault && c.at == 0 }

// empty reports whether the cell is a blank that shows nothing, so a row can
// end before it.
func (c cell) empty() bool {
	return (c.ch == ' ' || c.ch == 0) && c.bg.kind == colDefault && c.at&(atReverse|atUnderline) == 0
}

// sgrString applies the parameters of an SGR sequence (CSI ... m). Parameters
// are separated by ';'. A parameter that uses ':' inside, as in 38:2::r:g:b,
// is one extended color with an optional color space id.
func (s *screen) sgrString(raw string) {
	var flat []int
	for _, f := range strings.Split(raw, ";") {
		if !strings.Contains(f, ":") {
			n, err := strconv.Atoi(f)
			if err != nil || n < 0 {
				n = 0
			}
			flat = append(flat, n)
			continue
		}
		s.sgr(flat)
		flat = nil
		var sub []int
		for _, g := range strings.Split(f, ":") {
			n, err := strconv.Atoi(g)
			if err != nil || n < 0 {
				n = 0
			}
			sub = append(sub, n)
		}
		if len(sub) >= 3 && (sub[0] == 38 || sub[0] == 48) {
			args := sub[1:]
			if args[0] == 2 && len(args) >= 5 { // 2:cs:r:g:b
				args = append([]int{2}, args[2:]...)
			}
			s.sgr(append([]int{sub[0]}, args...))
		}
	}
	s.sgr(flat)
}

// sgr applies the parameters of an SGR sequence (CSI ... m) to the pen.
func (s *screen) sgr(ps []int) {
	p := &s.pen
	for i := 0; i < len(ps); i++ {
		n := ps[i]
		switch {
		case n == 0:
			*p = pen{}
		case n == 1:
			p.at |= atBold
		case n == 2:
			p.at |= atDim
		case n == 3:
			p.at |= atItalic
		case n == 4:
			p.at |= atUnderline
		case n == 7:
			p.at |= atReverse
		case n == 22:
			p.at &^= atBold | atDim
		case n == 23:
			p.at &^= atItalic
		case n == 24:
			p.at &^= atUnderline
		case n == 27:
			p.at &^= atReverse
		case n >= 30 && n <= 37:
			p.fg = color{colIndex, uint32(n - 30)}
		case n >= 90 && n <= 97:
			p.fg = color{colIndex, uint32(n - 90 + 8)}
		case n >= 40 && n <= 47:
			p.bg = color{colIndex, uint32(n - 40)}
		case n >= 100 && n <= 107:
			p.bg = color{colIndex, uint32(n - 100 + 8)}
		case n == 39:
			p.fg = color{}
		case n == 49:
			p.bg = color{}
		case n == 38 || n == 48:
			c, used := extColor(ps[i+1:])
			i += used
			if used == 0 {
				continue
			}
			if n == 38 {
				p.fg = c
			} else {
				p.bg = c
			}
		}
	}
}

// extColor reads the arguments of SGR 38 or 48: "5;n" or "2;r;g;b". It returns
// the color and the number of arguments used; zero when the arguments are
// malformed, so a broken sequence changes nothing.
func extColor(ps []int) (color, int) {
	if len(ps) >= 2 && ps[0] == 5 {
		if ps[1] > 255 {
			return color{}, 0
		}
		return color{colIndex, uint32(ps[1])}, 2
	}
	if len(ps) >= 4 && ps[0] == 2 {
		r, g, b := ps[1], ps[2], ps[3]
		if r > 255 || g > 255 || b > 255 {
			return color{}, 0
		}
		return color{colRGB, uint32(r)<<16 | uint32(g)<<8 | uint32(b)}, 4
	}
	return color{}, 0
}

// ---- mapping to Bellu_Theme tokens ----

// ansiTokens are the tokens of the 16 standard colors (design, Terminal_Screen).
// Entries 9 to 14 are the colors 1 to 6 mixed toward text-strong.
var ansiTokens = [16]theme.Token{
	"surface-base", "error", "success", "warning", "info", "syntax-keyword", "syntax-string", "text-base",
	"text-weak", "", "", "", "", "", "", "text-strong",
}

// brightMix is the share of text-strong in the colors 9 to 14.
const brightMix = 25

// termStyle turns cell colors into SGR parameters for one theme profile. A nil
// *termStyle draws plain text.
type termStyle struct {
	th       *theme.Theme
	mode     theme.Mode
	depth    theme.Depth
	noColor  bool
	pal      [16]theme.RGB
	fg0, bg0 theme.RGB // default foreground and background
	curFg    theme.RGB // cursor block text
	curBg    theme.RGB // cursor block, the primary token
}

// newTermStyle builds the style of a profile; it returns nil when the profile
// has neither a theme nor NO_COLOR, which draws plain text.
func newTermStyle(p theme.Profile) *termStyle {
	if p.NoColor {
		return &termStyle{noColor: true}
	}
	if p.Theme == nil {
		return nil
	}
	mode := p.Mode
	if mode == "" {
		mode = theme.Dark
	}
	depth := p.Depth
	if !depth.Valid() {
		depth = theme.Truecolor
	}
	st := &termStyle{th: p.Theme, mode: mode, depth: depth}
	get := func(tok theme.Token) theme.RGB {
		c, _ := p.Theme.Color(mode, tok)
		return c
	}
	strong := get("text-strong")
	for i, tok := range ansiTokens {
		if tok != "" {
			st.pal[i] = get(tok)
		}
	}
	for i := 9; i <= 14; i++ {
		st.pal[i] = mixRGB(st.pal[i-8], strong, brightMix)
	}
	st.fg0, st.bg0 = get("text-base"), get("surface-base")
	st.curFg, st.curBg = get("surface-base"), get("primary")
	return st
}

// mixRGB returns a moved pct percent toward b.
func mixRGB(a, b theme.RGB, pct int) theme.RGB {
	m := func(x, y uint8) uint8 { return uint8((int(x)*(100-pct) + int(y)*pct + 50) / 100) }
	return theme.RGB{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B)}
}

// rgb resolves a cell color; def is the color of the default kind.
func (st *termStyle) rgb(c color, def theme.RGB) theme.RGB {
	switch c.kind {
	case colIndex:
		if c.v < 16 {
			return st.pal[c.v]
		}
		return theme.PaletteColor(int(c.v)) // the xterm cube and gray ramp
	case colRGB:
		return theme.RGB{R: uint8(c.v >> 16), G: uint8(c.v >> 8), B: uint8(c.v)}
	}
	return def
}

// colorSGR is the SGR parameter that sets the foreground or background to c at
// the profile depth.
func (st *termStyle) colorSGR(c theme.RGB, fg bool) string {
	q, idx := theme.Quantize(c, st.depth)
	switch st.depth {
	case theme.Color256:
		if fg {
			return fmt.Sprintf("38;5;%d", idx)
		}
		return fmt.Sprintf("48;5;%d", idx)
	case theme.Color16:
		base := 30
		if !fg {
			base = 40
		}
		if idx < 8 {
			return strconv.Itoa(base + idx)
		}
		return strconv.Itoa(base + 60 + idx - 8)
	}
	if fg {
		return fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B)
	}
	return fmt.Sprintf("48;2;%d;%d;%d", q.R, q.G, q.B)
}

// style returns the SGR escape that draws c, "" when c needs none. With cursor
// set the cell is the cursor block.
func (st *termStyle) style(c cell, cursor bool) string {
	if st == nil {
		if cursor {
			return reverse
		}
		return ""
	}
	var codes []string
	if c.at&atBold != 0 {
		codes = append(codes, "1")
	}
	if c.at&atDim != 0 {
		codes = append(codes, "2")
	}
	if c.at&atItalic != 0 {
		codes = append(codes, "3")
	}
	if c.at&atUnderline != 0 {
		codes = append(codes, "4")
	}
	rev := c.at&atReverse != 0
	if st.noColor {
		if rev != cursor { // the cursor block inverts the cell
			codes = append(codes, "7")
		}
	} else if cursor {
		codes = append(codes, st.colorSGR(st.curFg, true), st.colorSGR(st.curBg, false))
	} else {
		fg, bg := st.rgb(c.fg, st.fg0), st.rgb(c.bg, st.bg0)
		if rev {
			fg, bg = bg, fg
		}
		codes = append(codes, st.colorSGR(fg, true))
		if c.bg.kind != colDefault || rev {
			codes = append(codes, st.colorSGR(bg, false))
		}
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[0;" + strings.Join(codes, ";") + "m"
}

// ---- drawing ----

// render draws the rows of the view. st is nil for plain text. The cursor is
// drawn only while the view is at the bottom of the screen and the program
// shows it.
func (s *screen) render(st *termStyle, cursor bool) []string {
	out := make([]string, s.rows)
	showCur := cursor && s.off == 0 && (s.curVis || st == nil)
	for i := range out {
		row := s.viewRow(i)
		cur := -1
		if showCur && i == s.r {
			cur = min(s.c, s.cols-1)
		}
		out[i] = drawRow(row, st, cur)
	}
	return out
}

// drawRow draws one row; cur is the column of the cursor block, or -1.
func drawRow(row []cell, st *termStyle, cur int) string {
	end := len(row)
	for end > 0 && row[end-1].empty() {
		end--
	}
	if cur >= end {
		end = min(cur+1, len(row))
	}
	var b strings.Builder
	last := ""
	for i := 0; i < end; i++ {
		c := row[i]
		if c.ch == 0 {
			c.ch = ' '
		}
		sty := st.style(c, i == cur)
		if sty != last {
			if sty == "" {
				b.WriteString(reset)
			} else {
				b.WriteString(sty)
			}
			last = sty
		}
		b.WriteRune(c.ch)
	}
	if last != "" {
		b.WriteString(reset)
	}
	return b.String()
}

// token returns the color of a Bellu_Theme token.
func (st *termStyle) token(tok theme.Token) theme.RGB {
	c, _ := st.th.Color(st.mode, tok)
	return c
}
