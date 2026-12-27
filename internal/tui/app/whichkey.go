package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Which_Key_Panel layout. A column is its key, two spaces, its title and a gap
// of one cell, so a cut title never touches the next column.
const (
	whichKeyKeyGap = 1
	whichKeyColGap = 2
)

// whichKeyColumns is the layout of the panel. By default entry i is in column
// i/Rows and row i%Rows; with RowMajor it is in row i/cols and column i%cols.
// Keys[c] and Titles[c] are the cells the key text and the title of column c
// take.
type whichKeyColumns struct {
	Rows         int
	RowMajor     bool
	Keys, Titles []int
}

// at returns the index of the entry in row r of column c.
func (p whichKeyColumns) at(r, c int) int {
	if p.RowMajor {
		return r*len(p.Keys) + c
	}
	return c*p.Rows + r
}

// measure fills the key and title widths of a layout with cols columns.
func measure(comps []keys.Completion, cols, rows int, rowMajor bool) whichKeyColumns {
	p := whichKeyColumns{Rows: rows, RowMajor: rowMajor, Keys: make([]int, cols), Titles: make([]int, cols)}
	for i, c := range comps {
		col := i / rows
		if rowMajor {
			col = i % cols
		}
		p.Keys[col] = max(p.Keys[col], render.Width(c.Key))
		p.Titles[col] = max(p.Titles[col], render.Width(c.Title))
	}
	return p
}

// width is the cells the columns take with full keys and titles.
func (p whichKeyColumns) width() int {
	w := 0
	for c := range p.Keys {
		w += p.Keys[c] + whichKeyKeyGap + p.Titles[c]
	}
	return w + whichKeyColGap*(len(p.Keys)-1)
}

// planWhichKey uses the fewest columns that show every entry with its full key
// and title in maxRows rows and inner cells. When no layout fits it uses the
// fewest columns that fit the rows and cuts the widest titles first.
func planWhichKey(comps []keys.Completion, inner, maxRows int, rowMajor bool) whichKeyColumns {
	n := len(comps)
	// Prefer a compact panel when the screen is tall.
	for _, rowsCap := range []int{min(maxRows, whichKeyPreferredRows), maxRows} {
		if p, ok := fitWhichKey(comps, inner, rowsCap, rowMajor); ok {
			return p
		}
	}
	cols := max((n+maxRows-1)/maxRows, 1)
	rows := (n + cols - 1) / cols
	p := measure(comps, cols, rows, rowMajor)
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

// whichKeyPreferredRows is the row count the panel tries first.
const whichKeyPreferredRows = 10

// fitWhichKey returns the layout with the fewest columns that shows every
// entry in full in maxRows rows and inner cells.
func fitWhichKey(comps []keys.Completion, inner, maxRows int, rowMajor bool) (whichKeyColumns, bool) {
	n := len(comps)
	for cols := 1; cols <= n; cols++ {
		rows := (n + cols - 1) / cols
		if rows > maxRows {
			continue
		}
		if p := measure(comps, cols, rows, rowMajor); p.width() <= inner {
			return p, true
		}
	}
	return whichKeyColumns{}, false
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

// whichKeyShort holds the short title the panel uses for an action whose
// palette title is long, so that no title is cut at 60 columns (Requirement
// 6.10). The reference titles are used where the reference has the action.
var whichKeyShort = map[keys.Action]string{
	"sidebar.projects_select":     "Open project",
	"sidebar.projects_new":        "Add session",
	"sidebar.projects_prev":       "Previous row",
	"sidebar.projects_next":       "Next row",
	"agent.list":                  "Switch agent",
	"app.sidebar.toggle":          "Sidebar",
	"session.compact":             "Compact",
	"panel.terminal_select":       "Terminals",
	"composer.editor":             "Open editor",
	"find.open":                   "Find",
	"timeline.jump_message":       "Jump to msg",
	"session.view_media":          "View media",
	"session.list":                "Sessions",
	"pane.focus_left":             "Session pane",
	"pane.focus_right":            "Right pane",
	"model.list":                  "Switch model",
	"session.new":                 "New session",
	"app.exit":                    "Exit",
	"composer.queue":              "Queue prompt",
	"app.status":                  "Status",
	"panel.terminal_toggle":       "Terminal",
	"panel.terminal_hide":         "Terminal off",
	"tab.close":                   "Close tab",
	"session.export":              "Export",
	"session.undo":                "Undo",
	"session.copy_last_assistant": "Copy reply",
}

// whichKeyTabs are the actions that jump to a tab slot. The panel shows them
// as one row.
var whichKeyTabs = map[keys.Action]bool{
	keys.ActTabSlot1: true, keys.ActTabSlot2: true, keys.ActTabSlot3: true, keys.ActTabSlot4: true,
	keys.ActTabSlot5: true, keys.ActTabSlot6: true, keys.ActTabSlot7: true, keys.ActTabSlot8: true,
	keys.ActTabSlot9: true, keys.ActTabSlot10: true,
}

// whichKeyEntries gives the entries the panel draws: the short title of each
// action and one "0-9" row for the tab slots.
func whichKeyEntries(comps []keys.Completion) []keys.Completion {
	out := make([]keys.Completion, 0, len(comps))
	tabs := -1
	for _, c := range comps {
		if whichKeyTabs[c.Action] {
			if tabs < 0 {
				tabs = len(out)
				out = append(out, keys.Completion{Key: "0-9", Action: keys.ActTabSlot1, Title: "Go to tab"})
			}
			continue
		}
		if t, ok := whichKeyShort[c.Action]; ok {
			c.Title = t
		}
		out = append(out, c)
	}
	return out
}

// WhichKeyLines draws the Which_Key_Panel for the completions of a pending
// leader sequence: a box w cells wide listing each second key with its action
// name, in as many columns as needed, and at most h rows tall. Keys of a column
// are aligned, and every column ends in a blank cell so a cut title never
// touches the next column. It returns nil when there is nothing to show or no
// room.
func WhichKeyLines(comps []keys.Completion, w, h int, rowMajor ...bool) []string {
	comps = whichKeyEntries(comps)
	if len(comps) == 0 || w < 12 || h < 3 {
		return nil
	}
	inner := w - 4
	p := planWhichKey(comps, inner, h-2, len(rowMajor) > 0 && rowMajor[0])
	title := "─ Leader: press a key "
	out := []string{"┌" + title + strings.Repeat("─", max(w-2-render.Width(title), 0)) + "┐"}
	for r := 0; r < min(p.Rows, h-2); r++ {
		var sb strings.Builder
		for c := range p.Keys {
			cw := p.Keys[c] + whichKeyKeyGap + p.Titles[c]
			if c < len(p.Keys)-1 {
				cw += whichKeyColGap
			}
			sb.WriteString(padTo(whichKeyCell(comps, p.at(r, c), p.Keys[c], p.Titles[c]), cw))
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
	return padTo(render.Truncate(comps[i].Key, kw), kw) + strings.Repeat(" ", whichKeyKeyGap) + render.Truncate(comps[i].Title, tw)
}

// overlayWhichKey draws the panel over the bottom rows of the body.
func overlayWhichKey(rows []string, comps []keys.Completion, w int, rowMajor bool) {
	panel := WhichKeyLines(comps, w, len(rows), rowMajor)
	for i, l := range panel {
		rows[len(rows)-len(panel)+i] = padTo(l, w)
	}
}
