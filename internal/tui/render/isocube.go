package render

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// The Bellu isometric block, the mark of a project in the Web_App, drawn with
// half blocks: a light top face, the base color on the front and a dark side.

// isoFaces are the top, front and side colors of a block of base color c.
func isoFaces(c theme.RGB) (top, front, side theme.RGB) {
	return Blend(c, theme.RGB{R: 255, G: 255, B: 255}, 0.35), c, Blend(c, theme.RGB{}, 0.4)
}

// IsoCube is the small block, two cells on one row: the top face over the
// front and the side face.
func IsoCube(c theme.RGB) string {
	top, front, side := isoFaces(c)
	return FG(top.R, top.G, top.B) + BG(front.R, front.G, front.B) + "▀" +
		BG(side.R, side.G, side.B) + "▀" + Reset
}

// isoBig is the big block as pixels, two pixel rows per terminal row: 'T' top
// face, 'F' front, 'S' side, '.' empty.
var isoBig = []string{
	"..TT..",
	"TTTTTT",
	"FFFSSS",
	"FFFSSS",
	"FFFSSS",
	".FFSS.",
}

// IsoCubeBig is the big block, six cells on three rows.
func IsoCubeBig(c theme.RGB) []string { return isoRows(c, isoBig) }


// isoMid is the block of the project rows: four cells on two rows, a small
// hexagon with the three faces.
var isoMid = []string{
	".TT.",
	"TTTT",
	"FFSS",
	".FS.",
}

// IsoCubeMid is the block of the project rows, four cells on two rows.
func IsoCubeMid(c theme.RGB) []string { return isoRows(c, isoMid) }

func isoRows(c theme.RGB, px []string) []string {
	top, front, side := isoFaces(c)
	col := map[byte]*theme.RGB{'T': &top, 'F': &front, 'S': &side}
	var out []string
	for y := 0; y+1 < len(px); y += 2 {
		var b strings.Builder
		for x := 0; x < len(px[y]); x++ {
			u, d := col[px[y][x]], col[px[y+1][x]]
			switch {
			case u == nil && d == nil:
				b.WriteString(Reset + " ")
			case u == nil:
				b.WriteString(Reset + FG(d.R, d.G, d.B) + "▄")
			case d == nil:
				b.WriteString(Reset + FG(u.R, u.G, u.B) + "▀")
			case u == d:
				b.WriteString(Reset + FG(u.R, u.G, u.B) + "█")
			default:
				b.WriteString(FG(u.R, u.G, u.B) + BG(d.R, d.G, d.B) + "▀")
			}
		}
		b.WriteString(Reset)
		out = append(out, b.String())
	}
	return out
}
