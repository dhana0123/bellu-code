package home

import "strings"

// The arrow mark of the logo, drawn as a shaded tile: `▒` is the red tile,
// `░` a cell on the edge of a chevron, a space a cell inside a chevron. It is
// computed from the geometry of bellu-code-icon.svg (a 419 × 419 square with
// two chevrons), so it can be drawn at any height.

// markSize is the side of the icon square in SVG units.
const markSize = 419.0

// markChevrons are the two chevrons of the icon.
var markChevrons = [][][2]float64{
	{{319, 122.058}, {121, 36}, {175.525, 128.158}, {121, 209.684}},
	{{319, 295.742}, {121, 209.684}, {175.525, 301.842}, {121, 383.368}},
}

// inPolygon reports whether (x, y) is inside the polygon (even-odd rule).
func inPolygon(x, y float64, poly [][2]float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		xi, yi, xj, yj := poly[i][0], poly[i][1], poly[j][0], poly[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

// markWidth is the width in cells of the mark rows tall: a terminal cell is
// about twice as tall as it is wide, so the square needs about two columns a
// row, a little more to match the wordmark weight.
func markWidth(rows int) int { return rows*2 + rows/3 }

// markRows draws the mark rows tall. Each cell samples 6 × 6 points of its
// area: little chevron is tile (`▒`), mostly chevron is a space, and a cell
// in between is an edge (`░`); see markBounds.
func markRows(rows int) []string {
	cols := markWidth(rows)
	markLo, markHi := markBounds(rows)
	const n = 6
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		var b strings.Builder
		for c := 0; c < cols; c++ {
			hit := 0
			for sy := 0; sy < n; sy++ {
				for sx := 0; sx < n; sx++ {
					x := (float64(c) + (float64(sx)+0.5)/n) * markSize / float64(cols)
					y := (float64(r) + (float64(sy)+0.5)/n) * markSize / float64(rows)
					for _, p := range markChevrons {
						if inPolygon(x, y, p) {
							hit++
							break
						}
					}
				}
			}
			switch cov := float64(hit) / (n * n); {
			case cov < markLo:
				b.WriteString("▒")
			case cov > markHi:
				b.WriteString(" ")
			default:
				b.WriteString("░")
			}
		}
		out[r] = b.String()
	}
	return out
}

// markBounds are the coverage bounds of the edge cells: a small mark needs
// tighter edges to keep the chevrons apart.
func markBounds(rows int) (lo, hi float64) {
	if rows >= 12 {
		return 0.15, 0.85
	}
	return 0.3, 0.7
}
