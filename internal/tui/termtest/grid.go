package termtest

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rivo/uniseg"
)

// Cell is one terminal cell: the grapheme shown and the SGR style active on it.
// Style is the canonical SGR parameter string ("" for the default style).
type Cell struct {
	Text  string
	Style string
}

// Grid is a width x height cell grid.
type Grid struct {
	W, H  int
	Cells [][]Cell // Cells[row][col]
}

// NewGrid returns a blank grid whose cells hold a space.
func NewGrid(w, h int) Grid {
	g := Grid{W: w, H: h, Cells: make([][]Cell, h)}
	for r := range g.Cells {
		g.Cells[r] = make([]Cell, w)
		for c := range g.Cells[r] {
			g.Cells[r][c] = Cell{Text: " "}
		}
	}
	return g
}

// Rows returns the text of each row with trailing blanks trimmed.
func (g Grid) Rows() []string {
	out := make([]string, g.H)
	for r, row := range g.Cells {
		var b strings.Builder
		for _, c := range row {
			b.WriteString(c.Text)
		}
		out[r] = strings.TrimRight(b.String(), " ")
	}
	return out
}

// ParseANSI renders a styled string (text, newlines, SGR sequences) into a w x h grid.
// Content beyond the grid is clipped. Other escape sequences are ignored.
func ParseANSI(s string, w, h int) Grid {
	g := NewGrid(w, h)
	row, col := 0, 0
	var style string
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				style = applySGR(style, s[i+2:j])
			}
			i = j + 1
			continue
		}
		if s[i] == '\r' {
			col = 0
			i++
			continue
		}
		if s[i] == '\n' {
			row++
			col = 0
			i++
			continue
		}
		cl, _, width, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
		i += len(cl)
		if width == 0 || row >= h {
			continue
		}
		if col+width <= w {
			g.Cells[row][col] = Cell{Text: cl, Style: style}
			for k := 1; k < width; k++ {
				g.Cells[row][col+k] = Cell{Text: "", Style: style}
			}
		}
		col += width
	}
	return g
}

// applySGR folds one SGR parameter list into the canonical style string.
// An empty list or "0" resets; any other list is appended (later codes win on replay).
func applySGR(cur, params string) string {
	if params == "" || params == "0" {
		return ""
	}
	parts := strings.Split(params, ";")
	if parts[0] == "0" {
		params = strings.Join(parts[1:], ";")
		cur = ""
	}
	if params == "" {
		return cur
	}
	if cur == "" {
		return params
	}
	return cur + ";" + params
}

// Encode serialises the grid: a size line, text rows, then one line per style run.
func (g Grid) Encode() string {
	var b strings.Builder
	fmt.Fprintf(&b, "size %dx%d\n", g.W, g.H)
	for _, r := range g.Rows() {
		b.WriteString("|" + r + "\n")
	}
	for r, row := range g.Cells {
		for c := 0; c < len(row); {
			if row[c].Style == "" {
				c++
				continue
			}
			e := c
			for e < len(row) && row[e].Style == row[c].Style {
				e++
			}
			fmt.Fprintf(&b, "@ %d %d %d %s\n", r, c, e-c, row[c].Style)
			c = e
		}
	}
	return b.String()
}

// DecodeGrid parses the output of Encode.
func DecodeGrid(s string) (Grid, error) {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	var w, h int
	if len(lines) == 0 {
		return Grid{}, fmt.Errorf("termtest: empty frame")
	}
	if _, err := fmt.Sscanf(lines[0], "size %dx%d", &w, &h); err != nil || len(lines) < 1+h {
		return Grid{}, fmt.Errorf("termtest: bad frame header")
	}
	var text strings.Builder
	for r := 0; r < h; r++ {
		ln := lines[1+r]
		if !strings.HasPrefix(ln, "|") {
			return Grid{}, fmt.Errorf("termtest: bad text row %d", r)
		}
		text.WriteString(ln[1:])
		text.WriteByte('\n')
	}
	g := ParseANSI(strings.TrimSuffix(text.String(), "\n"), w, h)
	for _, ln := range lines[1+h:] {
		f := strings.SplitN(ln, " ", 5)
		if len(f) != 5 || f[0] != "@" {
			return Grid{}, fmt.Errorf("termtest: bad style line %q", ln)
		}
		var n [3]int
		for i := range n {
			v, err := strconv.Atoi(f[1+i])
			if err != nil {
				return Grid{}, fmt.Errorf("termtest: bad style line %q", ln)
			}
			n[i] = v
		}
		if n[0] < 0 || n[0] >= h || n[1] < 0 || n[1]+n[2] > w {
			return Grid{}, fmt.Errorf("termtest: style run out of range %q", ln)
		}
		for c := n[1]; c < n[1]+n[2]; c++ {
			g.Cells[n[0]][c].Style = f[4]
		}
	}
	return g, nil
}

// FirstDiff returns the row and column (0-based) of the first differing cell in
// row-major order, or ok=false when the grids are equal. A size mismatch reports 0,0.
func FirstDiff(want, got Grid) (row, col int, ok bool) {
	if want.W != got.W || want.H != got.H {
		return 0, 0, true
	}
	for r := 0; r < want.H; r++ {
		for c := 0; c < want.W; c++ {
			if want.Cells[r][c] != got.Cells[r][c] {
				return r, c, true
			}
		}
	}
	return 0, 0, false
}
