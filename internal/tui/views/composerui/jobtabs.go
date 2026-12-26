package composerui

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// The Composer_Job_Tabs row (Requirement 22.51): the tab names with the active
// one in bold `text-strong` and the others in `text-weak`, the `esc` close hint
// at the right, and below it the items of the active tab.

// JobTabsMaxItems is the most item rows shown under the tab row.
const JobTabsMaxItems = 5

// JobTabsHint is the close hint at the right of the tab row.
const JobTabsHint = "esc close"

// JobRow is one item row of the active tab.
type JobRow struct {
	Title, Detail string
	Busy          bool
}

// JobTabsData is what JobTabsRows draws.
type JobTabsData struct {
	Tabs   []string // names of the tabs that have items, in display order
	Active int      // index in Tabs
	Items  []JobRow
	Cursor int
	// Empty is shown instead of the tabs when no tab has items.
	Empty string
	// Notice is a one-line message under the items (a failed load or kill).
	Notice string
}

// JobTabsRows draws the row and the item rows, each exactly w cells wide, with
// the Bellu_Theme tokens only. w below 8 draws nothing.
func JobTabsRows(d JobTabsData, w int, paint Painter) []string {
	if w < 8 {
		return nil
	}
	hint := paint.paint("text-weak", JobTabsHint)
	hw := render.Width(JobTabsHint)
	var left strings.Builder
	if len(d.Tabs) == 0 {
		left.WriteString(paint.paint("text-weak", d.Empty))
	}
	for i, t := range d.Tabs {
		if i > 0 {
			left.WriteString("  ")
		}
		if i == d.Active {
			left.WriteString(render.Bold + paint.paint("text-strong", t) + render.Reset)
		} else {
			left.WriteString(paint.paint("text-weak", t))
		}
	}
	room := max(w-hw-2, 0)
	l := left.String()
	if render.Width(l) > room {
		l = render.Truncate(l, room)
	}
	out := []string{pad(l, w-hw) + hint}
	if len(d.Tabs) == 0 {
		return out
	}
	start := 0
	if d.Cursor >= JobTabsMaxItems {
		start = d.Cursor - JobTabsMaxItems + 1
	}
	for i := start; i < len(d.Items) && i < start+JobTabsMaxItems; i++ {
		it := d.Items[i]
		mark := "  "
		if i == d.Cursor {
			mark = paint.paint("primary", "> ")
		}
		state := " "
		if it.Busy {
			state = paint.paint("primary", "*")
		}
		title := paint.paint("text-strong", it.Title)
		line := mark + state + " " + title
		if it.Detail != "" {
			line += "  " + paint.paint("text-weak", it.Detail)
		}
		out = append(out, pad(render.Truncate(line, w), w))
	}
	if d.Notice != "" {
		out = append(out, pad(render.Truncate(paint.paint("text-weak", d.Notice), w), w))
	}
	return out
}

func pad(s string, w int) string {
	if n := render.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// ensure the token names used here are Bellu_Theme tokens.
var _ = []theme.Token{"text-strong", "text-weak", "primary"}
