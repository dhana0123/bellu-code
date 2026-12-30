package render

import "strings"

// Pos is a cell of a Grid: Row counts from the first row, Col from the first
// cell of the row.
type Pos struct{ Row, Col int }

// GridRow is one row of cells. Lead is the number of cells at the left that
// are decoration (the row gutter, line numbers, the left border), Trail the
// number of cells at the right (the right border). SelectionText skips them.
type GridRow struct {
	Text  string
	Lead  int
	Trail int
}

// Grid is the rows a view drew in one frame.
type Grid []GridRow

// Plain returns s without escape sequences.
func Plain(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	for _, sg := range segments(s) {
		if !sg.esc {
			b.WriteString(sg.text)
		}
	}
	return b.String()
}

// borderGlyphs are the cells that frame content: box drawing lines and bars.
const borderGlyphs = "│┃┆┇┊┋║▏▎▍▕▌▐┌┐└┘├┤┬┴┼╭╮╰╯─━"

// DecorationWidth returns the width of the leading decoration of a plain row:
// the border glyphs at its start and the one space after them. A row without a
// border has none.
func DecorationWidth(plain string) int {
	w := 0
	cut := 0
	for i, r := range plain {
		if !strings.ContainsRune(borderGlyphs, r) {
			cut = i
			break
		}
		w++
		cut = i + len(string(r))
	}
	if w == 0 {
		return 0
	}
	if cut < len(plain) && plain[cut] == ' ' {
		w++
	}
	return w
}

// SelectionText returns the text of the cells from to (both included, in
// either order) as a user would paste it. It joins the rows with line breaks,
// leaves out the Lead and Trail cells of each row (the gutter, the borders and
// the line-number columns) and removes the trailing spaces of each line
// (Requirement 21.91). Rows outside the grid are ignored.
func SelectionText(g Grid, from, to Pos) string {
	if len(g) == 0 {
		return ""
	}
	if to.Row < from.Row || (to.Row == from.Row && to.Col < from.Col) {
		from, to = to, from
	}
	// An end outside the grid is moved to the nearest edge of the grid, so the
	// first or last row is selected whole on that side.
	if from.Row < 0 {
		from = Pos{}
	}
	if to.Row > len(g)-1 {
		to = Pos{Row: len(g) - 1, Col: int(^uint(0)>>1) - 1}
	}
	if from.Row > to.Row {
		return ""
	}
	lines := make([]string, 0, to.Row-from.Row+1)
	for r := from.Row; r <= to.Row; r++ {
		lo, hi := 0, int(^uint(0)>>1)
		if r == from.Row {
			lo = max(from.Col, 0)
		}
		if r == to.Row {
			hi = to.Col + 1
		}
		lines = append(lines, rowCells(g[r], lo, hi))
	}
	return strings.Join(lines, "\n")
}

// rowCells returns the cells of row in [lo, hi) outside its Lead and Trail
// cells, without trailing spaces.
func rowCells(row GridRow, lo, hi int) string {
	plain := Plain(row.Text)
	lo = max(lo, row.Lead)
	hi = min(hi, Width(plain)-max(row.Trail, 0))
	if lo >= hi {
		return ""
	}
	var b strings.Builder
	col := 0
	for _, sg := range segments(plain) {
		if col >= hi {
			break
		}
		if col >= lo {
			b.WriteString(sg.text)
		}
		col += sg.width
	}
	return strings.TrimRight(b.String(), " ")
}

// Highlight returns s with the cells [c0, c1) wrapped in on and off. A cell
// escape sequence inside the span is followed by on again, so a color the row
// sets does not end the highlight. A row shorter than c1 is padded with spaces
// so the highlight reaches c1.
func Highlight(s string, c0, c1 int, on, off string) string {
	if c1 <= c0 || c1 <= 0 {
		return s
	}
	c0 = max(c0, 0)
	if w := Width(s); w < c1 {
		s += strings.Repeat(" ", c1-w)
	}
	var b strings.Builder
	col := 0
	open := false
	for _, sg := range segments(s) {
		in := col >= c0 && col < c1
		if sg.esc {
			b.WriteString(sg.text)
			if open && col < c1 {
				b.WriteString(on)
			}
			continue
		}
		if in && !open {
			b.WriteString(on)
			open = true
		}
		if !in && open {
			b.WriteString(off)
			open = false
		}
		b.WriteString(sg.text)
		col += sg.width
	}
	if open {
		b.WriteString(off)
	}
	return b.String()
}

// Crop returns the plain text of the cells [c0, c1) of s.
func Crop(s string, c0, c1 int) string {
	var b strings.Builder
	col := 0
	for _, sg := range segments(s) {
		if sg.esc {
			continue
		}
		if col >= c1 {
			break
		}
		if col >= c0 {
			b.WriteString(sg.text)
		}
		col += sg.width
	}
	return b.String()
}

// ReplaceCell returns s with the cell at col replaced by f of its text. A row
// shorter than col is padded with spaces first. Escape sequences before the
// cell stay, so the rest of the row keeps its style.
func ReplaceCell(s string, col int, f func(cell string) string) string {
	if col < 0 {
		return s
	}
	if w := Width(s); w <= col {
		s += strings.Repeat(" ", col-w+1)
	}
	var b strings.Builder
	c := 0
	for _, sg := range segments(s) {
		if !sg.esc && c == col {
			b.WriteString(f(sg.text))
		} else {
			b.WriteString(sg.text)
		}
		if !sg.esc {
			c += sg.width
		}
	}
	return b.String()
}

// CropStyled returns the cells c0 up to c1 of s with their styles: the escape
// sequences before c0 that are still in effect come first, the ones inside
// the range stay, and the result ends with a reset. A row shorter than c1 is
// not padded.
func CropStyled(s string, c0, c1 int) string {
	var b strings.Builder
	var pending strings.Builder // escapes seen before c0
	col := 0
	for _, sg := range segments(s) {
		if sg.esc {
			if col < c0 {
				pending.WriteString(sg.text)
			} else if col < c1 {
				b.WriteString(sg.text)
			}
			continue
		}
		if col >= c1 {
			break
		}
		if col >= c0 {
			if pending.Len() > 0 {
				b.WriteString(pending.String())
				pending.Reset()
			}
			b.WriteString(sg.text)
		}
		col += sg.width
	}
	return b.String() + Reset
}
