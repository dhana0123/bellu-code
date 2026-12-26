package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Which_Key_Panel layout. A column is its key, two spaces, its title and a gap
// of one cell, so a cut title never touches the next column.
const (
	whichKeyKeyGap = 2
	whichKeyColGap = 1
)

// whichKeyColumns is the layout of the panel: entry i is in column i/Rows and
// row i%Rows. Keys[c] and Titles[c] are the cells the key text and the title of
// column c take.
type whichKeyColumns struct {
	Rows         int
	Keys, Titles []int
}

// planWhichKey uses the fewest columns that show every entry in maxRows rows.
// Each column is as wide as its longest key and title; when the box is too
// narrow the widest titles are cut first.
func planWhichKey(comps []keys.Completion, inner, maxRows int) whichKeyColumns {
	n := len(comps)
	cols := max((n+maxRows-1)/maxRows, 1)
	rows := (n + cols - 1) / cols
	p := whichKeyColumns{Rows: rows, Keys: make([]int, cols), Titles: make([]int, cols)}
	for i, c := range comps {
		col := i / rows
		p.Keys[col] = max(p.Keys[col], render.Width(c.Key))
		p.Titles[col] = max(p.Titles[col], render.Width(c.Title))
	}
	avail := inner
	for col := range p.Keys {
		// A key wider than half of its share of the box is cut.
		p.Keys[col] = min(p.Keys[col], max(inner/(2*cols), 1))
		avail -= p.Keys[col] + whichKeyKeyGap
		if col < cols-1 {
			avail -= whichKeyColGap
		}
	}
	shrinkTitles(p.Titles, avail)
	return p
}

// shrinkTitles cuts the widest titles one cell at a time until they sum to at
// most avail, and keeps at least one cell for each.
func shrinkTitles(titles []int, avail int) {
	sum := 0
	for _, t := range titles {
		sum += t
	}
	for sum > avail {
		w := 0
		for i, t := range titles {
			if t > titles[w] {
				w = i
			}
		}
		if titles[w] <= 1 {
			return
		}
		titles[w]--
		sum--
	}
}

// WhichKeyLines draws the Which_Key_Panel for the completions of a pending
// leader sequence: a box w cells wide listing each second key with its action
// name, in as many columns as needed, and at most h rows tall. Keys of a column
// are aligned, and every column ends in a blank cell so a cut title never
// touches the next column. It returns nil when there is nothing to show or no
// room.
func WhichKeyLines(comps []keys.Completion, w, h int) []string {
	if len(comps) == 0 || w < 12 || h < 3 {
		return nil
	}
	inner := w - 4
	p := planWhichKey(comps, inner, h-2)
	title := "─ Leader: press a key "
	out := []string{"┌" + title + strings.Repeat("─", max(w-2-render.Width(title), 0)) + "┐"}
	for r := 0; r < min(p.Rows, h-2); r++ {
		var sb strings.Builder
		for c := range p.Keys {
			cw := p.Keys[c] + whichKeyKeyGap + p.Titles[c]
			if c < len(p.Keys)-1 {
				cw += whichKeyColGap
			}
			sb.WriteString(padTo(whichKeyCell(comps, c*p.Rows+r, p.Keys[c], p.Titles[c]), cw))
		}
		out = append(out, "│ "+padTo(render.Truncate(sb.String(), inner), inner)+" │")
	}
	return append(out, "└"+strings.Repeat("─", w-2)+"┘")
}

// whichKeyCell draws entry i: the key padded to kw cells, two spaces and the
// title cut to tw cells.
func whichKeyCell(comps []keys.Completion, i, kw, tw int) string {
	if i >= len(comps) {
		return ""
	}
	return padTo(render.Truncate(comps[i].Key, kw), kw) + "  " + render.Truncate(comps[i].Title, tw)
}

// overlayWhichKey draws the panel over the bottom rows of the body.
func overlayWhichKey(rows []string, comps []keys.Completion, w int) {
	panel := WhichKeyLines(comps, w, len(rows))
	for i, l := range panel {
		rows[len(rows)-len(panel)+i] = padTo(l, w)
	}
}
