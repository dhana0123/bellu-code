package panels

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func bellu(t testing.TB, depth theme.Depth) theme.Profile {
	t.Helper()
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	return theme.Profile{Theme: th, Mode: theme.Dark, Depth: depth}
}

func tokenRGB(t testing.TB, tok theme.Token) theme.RGB {
	t.Helper()
	p := bellu(t, theme.Truecolor)
	c, err := p.Theme.Color(p.Mode, tok)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func fgOf(c theme.RGB) string { return fmt.Sprintf("38;2;%d;%d;%d", c.R, c.G, c.B) }
func bgOf(c theme.RGB) string { return fmt.Sprintf("48;2;%d;%d;%d", c.R, c.G, c.B) }

func TestSGRSetsColorsAndAttributes(t *testing.T) {
	s := newScreen(40, 3)
	s.Write([]byte("\x1b[1;3;4;7;31;44mA\x1b[0mB\x1b[91;102mC\x1b[38;5;196mD\x1b[48;2;1;2;3mE\x1b[38:2::9:8:7mF\x1b[22;23;24;27;39;49mG"))
	row := s.grid[0]
	if c := row[0]; c.at != atBold|atItalic|atUnderline|atReverse || c.fg != (color{colIndex, 1}) || c.bg != (color{colIndex, 4}) {
		t.Errorf("A: %+v", c)
	}
	if c := row[1]; c.fg.kind != colDefault || c.bg.kind != colDefault || c.at != 0 {
		t.Errorf("reset: %+v", c)
	}
	if c := row[2]; c.fg != (color{colIndex, 9}) || c.bg != (color{colIndex, 10}) {
		t.Errorf("bright: %+v", c)
	}
	if c := row[3]; c.fg != (color{colIndex, 196}) || c.bg != (color{colIndex, 10}) {
		t.Errorf("256: %+v", c)
	}
	if c := row[4]; c.bg != (color{colRGB, 0x010203}) {
		t.Errorf("24-bit background: %+v", c)
	}
	if c := row[5]; c.fg != (color{colRGB, 0x090807}) {
		t.Errorf("colon form: %+v", c)
	}
	if c := row[6]; c.at != 0 || c.fg.kind != colDefault || c.bg.kind != colDefault {
		t.Errorf("attribute and color resets: %+v", c)
	}
	// A broken extended color changes nothing and does not eat the next parameter.
	s.Write([]byte("\x1b[0m\x1b[38;5m\x1b[48;2;1;2m\x1b[38;5;300mH"))
	if c := s.grid[0][7]; c.fg.kind != colDefault || c.bg.kind != colDefault {
		t.Errorf("malformed: %+v", c)
	}
}

func TestStandardColorsMapToThemeTokens(t *testing.T) {
	st := newTermStyle(bellu(t, theme.Truecolor))
	want := map[int]theme.Token{0: "surface-base", 1: "error", 2: "success", 3: "warning", 4: "info",
		5: "syntax-keyword", 6: "syntax-string", 7: "text-base", 8: "text-weak", 15: "text-strong"}
	for i, tok := range want {
		got := st.style(cell{ch: 'x', fg: color{colIndex, uint32(i)}}, false)
		if !strings.Contains(got, fgOf(tokenRGB(t, tok))) {
			t.Errorf("color %d: %q does not use %s", i, got, tok)
		}
	}
	strong := tokenRGB(t, "text-strong")
	for i := 9; i <= 14; i++ {
		base := tokenRGB(t, want[i-8])
		exp := fgOf(mixRGB(base, strong, 25))
		if got := st.style(cell{ch: 'x', fg: color{colIndex, uint32(i)}}, false); !strings.Contains(got, exp) {
			t.Errorf("color %d: %q, want %s", i, got, exp)
		}
	}
	// Default foreground, default background and the cursor block.
	if got := st.style(cell{ch: 'x'}, false); !strings.Contains(got, fgOf(tokenRGB(t, "text-base"))) || strings.Contains(got, ";48;") {
		t.Errorf("default cell: %q", got)
	}
	if got := st.style(cell{ch: 'x'}, true); !strings.Contains(got, bgOf(tokenRGB(t, "primary"))) || !strings.Contains(got, fgOf(tokenRGB(t, "surface-base"))) {
		t.Errorf("cursor: %q", got)
	}
	if p := tokenRGB(t, "primary"); p.Hex() != "#ff4a23" {
		t.Errorf("primary is %s", p.Hex())
	}
	// Reverse video swaps the default colors: text on the surface color.
	got := st.style(cell{ch: 'x', at: atReverse}, false)
	if !strings.Contains(got, fgOf(tokenRGB(t, "surface-base"))) || !strings.Contains(got, bgOf(tokenRGB(t, "text-base"))) {
		t.Errorf("reverse: %q", got)
	}
	// 256-color cube and 24-bit values pass through.
	cube := theme.PaletteColor(196)
	if got := st.style(cell{ch: 'x', fg: color{colIndex, 196}}, false); !strings.Contains(got, fgOf(cube)) {
		t.Errorf("cube: %q", got)
	}
	if got := st.style(cell{ch: 'x', bg: color{colRGB, 0x0a0b0c}}, false); !strings.Contains(got, bgOf(theme.RGB{R: 10, G: 11, B: 12})) {
		t.Errorf("rgb: %q", got)
	}
}

func TestStyledRowsAreReducedToTheColorDepth(t *testing.T) {
	for _, d := range []theme.Depth{theme.Color256, theme.Color16} {
		st := newTermStyle(bellu(t, d))
		got := st.style(cell{ch: 'x', fg: color{colRGB, 0x336699}, bg: color{colIndex, 1}}, false)
		if strings.Contains(got, "38;2;") || strings.Contains(got, "48;2;") {
			t.Errorf("depth %d keeps 24-bit values: %q", d, got)
		}
		if d == theme.Color256 && !strings.Contains(got, "38;5;") {
			t.Errorf("depth 256: %q", got)
		}
	}
}

var colorParam = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Under NO_COLOR the screen draws attributes only (design: Color_Depth, NO_COLOR).
func TestNoColorDrawsAttributesOnly(t *testing.T) {
	s := newScreen(20, 2)
	s.Write([]byte("\x1b[1;31mred\x1b[0m \x1b[38;2;1;2;3;4mu\x1b[7mr"))
	st := newTermStyle(theme.Profile{NoColor: true})
	out := strings.Join(s.render(st, true), "\n")
	for _, m := range colorParam.FindAllString(out, -1) {
		for _, p := range strings.Split(strings.Trim(m, "\x1b[m"), ";") {
			switch p {
			case "", "0", "1", "2", "3", "4", "7":
			default:
				t.Fatalf("color parameter %q in %q", p, m)
			}
		}
	}
	if !strings.Contains(out, "\x1b[0;1m") || !strings.Contains(out, "red") {
		t.Errorf("bold lost: %q", out)
	}
}

func TestPlainLinesCarryNoEscapes(t *testing.T) {
	s := newScreen(20, 2)
	s.Write([]byte("\x1b[1;31mred\x1b[0m plain"))
	if got := s.Lines(false)[0]; got != "red plain" {
		t.Fatalf("%q", got)
	}
}

// Feature: bellu-code-tui, Property 63: Terminal_Screen applies attributes and keeps its bounds
// **Validates: Requirements 21.17, 21.18, 21.20**
func TestProp63CellsKeepTheirStyle(t *testing.T) {
	type seg struct {
		sgr  string
		pen  pen
		text string
	}
	termtest.Check(t, func(t *rapid.T) {
		s := newScreen(200, 3)
		var want []pen
		var p pen
		n := rapid.IntRange(1, 12).Draw(t, "segments")
		for i := 0; i < n; i++ {
			switch rapid.IntRange(0, 10).Draw(t, "sgr") {
			case 0:
				s.Write([]byte("\x1b[0m"))
				p = pen{}
			case 1:
				s.Write([]byte("\x1b[1m"))
				p.at |= atBold
			case 2:
				c := rapid.IntRange(0, 7).Draw(t, "c")
				s.Write([]byte(fmt.Sprintf("\x1b[%dm", 30+c)))
				p.fg = color{colIndex, uint32(c)}
			case 3:
				c := rapid.IntRange(0, 255).Draw(t, "c")
				s.Write([]byte(fmt.Sprintf("\x1b[48;5;%dm", c)))
				p.bg = color{colIndex, uint32(c)}
			case 4:
				r, g, b := rapid.IntRange(0, 255).Draw(t, "r"), rapid.IntRange(0, 255).Draw(t, "g"), rapid.IntRange(0, 255).Draw(t, "b")
				s.Write([]byte(fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)))
				p.fg = color{colRGB, uint32(r)<<16 | uint32(g)<<8 | uint32(b)}
			case 5:
				s.Write([]byte("\x1b[7;4m"))
				p.at |= atReverse | atUnderline
			case 6:
				s.Write([]byte("\x1b[39;49;22;27m"))
				p.fg, p.bg = color{}, color{}
				p.at &^= atBold | atDim | atReverse
			case 7:
				s.Write([]byte("\x1b[2;3m"))
				p.at |= atDim | atItalic
			case 8:
				s.Write([]byte("\x1b[23m"))
				p.at &^= atItalic
			case 9:
				c := rapid.IntRange(0, 7).Draw(t, "c")
				s.Write([]byte(fmt.Sprintf("\x1b[%dm", 90+c)))
				p.fg = color{colIndex, uint32(8 + c)}
			case 10:
				c := rapid.IntRange(0, 7).Draw(t, "c")
				s.Write([]byte(fmt.Sprintf("\x1b[%dm", 40+c)))
				p.bg = color{colIndex, uint32(c)}
			}
			text := rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "text")
			s.Write([]byte(text))
			for range text {
				want = append(want, p)
			}
		}
		for i, w := range want {
			c := s.grid[0][i]
			if c.fg != w.fg || c.bg != w.bg || c.at != w.at {
				t.Fatalf("cell %d: got fg %v bg %v at %b, want %+v", i, c.fg, c.bg, c.at, w)
			}
		}
	})
}

// Feature: bellu-code-tui, Property 63: Terminal_Screen applies attributes and keeps its bounds
// **Validates: Requirements 21.17, 21.18, 21.20**
func TestProp63ScrollbackIsBoundedAndNewest(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(3, 4500).Draw(t, "lines")
		s := newScreen(12, 3)
		for i := 0; i < k; i++ {
			s.Write([]byte(fmt.Sprintf("L%d\r\n", i)))
		}
		if s.ScrollbackLen() > ScrollbackMax || s.ScrollbackLen() != min(ScrollbackMax, k-2) {
			t.Fatalf("scrollback %d after %d lines", s.ScrollbackLen(), k)
		}
		last := s.back.lines[s.back.len()-1]
		if got := strings.TrimSpace(cellText(last)); got != fmt.Sprintf("L%d", k-3) {
			t.Fatalf("newest scrolled line %q, want L%d", got, k-3)
		}
		first := strings.TrimSpace(cellText(s.back.lines[0]))
		if want := fmt.Sprintf("L%d", max(k-2-ScrollbackMax, 0)); first != want {
			t.Fatalf("oldest kept line %q, want %s", first, want)
		}
	})
}

func cellText(r []cell) string {
	var b strings.Builder
	for _, c := range r {
		b.WriteRune(c.ch)
	}
	return b.String()
}

// Feature: bellu-code-tui, Property 63: Terminal_Screen applies attributes and keeps its bounds
// **Validates: Requirements 21.17, 21.18, 21.20**
func TestProp63AlternateScreenRestoresMain(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		s := newScreen(20, 5)
		for i := 0; i < rapid.IntRange(0, 30).Draw(t, "main lines"); i++ {
			s.Write([]byte(fmt.Sprintf("\x1b[3%dmmain %d\r\n", i%8, i)))
		}
		s.Write([]byte("tail"))
		beforeLines, beforeR, beforeC, beforeBack := s.Lines(false), s.r, s.c, s.ScrollbackLen()
		beforeGrid := fmt.Sprint(s.grid)
		s.Write([]byte("\x1b[?1049h"))
		finals := []string{"A", "B", "C", "D", "G", "H", "J", "K", "L", "M", "P", "S", "T", "X", "@", "d", "m", "r", "s", "u"}
		for i := 0; i < rapid.IntRange(0, 60).Draw(t, "alt writes"); i++ {
			switch rapid.IntRange(0, 3).Draw(t, "kind") {
			case 0:
				s.Write([]byte(rapid.StringMatching(`[ -~]{0,30}`).Draw(t, "text")))
			case 1:
				s.Write([]byte("\r\n\n"))
			case 2:
				s.Write([]byte("\x1b[" + rapid.StringMatching(`[0-9]{0,2}(;[0-9]{0,2}){0,2}`).Draw(t, "params") + rapid.SampledFrom(finals).Draw(t, "final")))
			case 3:
				s.Write([]byte(rapid.SampledFrom([]string{"\x1b7", "\x1b8", "\x1bM", "\x1bD", "\x1bE", "\x1b[?25l", "\x1b[?7l"}).Draw(t, "esc")))
			}
		}
		s.Write([]byte("\x1b[?1049l"))
		if s.Alt() || fmt.Sprint(s.grid) != beforeGrid || s.r != beforeR || s.c != beforeC || s.ScrollbackLen() != beforeBack {
			t.Fatalf("main screen not restored:\n%q\n%q", beforeLines, s.Lines(false))
		}
	})
}
