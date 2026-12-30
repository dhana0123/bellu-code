package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// listRow is one selectable row of a pickList.
type listRow struct {
	ID    string
	Title string
	Hint  string // right-aligned secondary text
	Group string // heading shown above the first row of each run of one group
	// GroupPaint, when set, styles the heading of the group (the Pinned heading
	// uses the primary token). It must keep the text width.
	GroupPaint func(string) string
	// Fields are the texts the filter searches, each on its own so that a
	// match never spans two fields. Title is searched when Fields is empty.
	Fields   []string
	Mark     bool // current choice
	Disabled bool
}

// pickList is a grouped list with a text filter. The filter is a
// case-insensitive substring match over the row fields, or, when refilter is
// set, whatever refilter decides (the command palette ranks with fuzzy scores).
type pickList struct {
	// searchH is the rows the search field took in the last render.
	searchH int
	// Empty is the message shown when no row is visible.
	Empty string
	// Placeholder is shown in the search line while the filter is empty.
	Placeholder string
	rows        []listRow
	filter      string
	refilter    func(query string)
	vis         []int // indexes into rows
	cursor      int   // index into vis
	top         int   // first displayed line
	shown       []int // vis index per displayed line of the last render, -1 for headings
}

func containsFold(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}

func (l *pickList) matches(r listRow) bool {
	if l.refilter != nil || l.filter == "" {
		return true
	}
	if len(r.Fields) == 0 {
		return containsFold(r.Title, l.filter)
	}
	for _, f := range r.Fields {
		if containsFold(f, l.filter) {
			return true
		}
	}
	return false
}

func (l *pickList) refresh() {
	l.vis = l.vis[:0]
	for i, r := range l.rows {
		if l.matches(r) {
			l.vis = append(l.vis, i)
		}
	}
	l.cursor = clamp(l.cursor, 0, len(l.vis)-1)
}

// setRows replaces the rows and keeps the cursor on the same row when it is
// still visible.
func (l *pickList) setRows(rows []listRow) {
	id := ""
	if r, ok := l.cur(); ok {
		id = r.ID
	}
	l.rows = rows
	l.refresh()
	for i, vi := range l.vis {
		if id != "" && l.rows[vi].ID == id {
			l.cursor = i
			return
		}
	}
}

// Visible returns the rows that match the filter, in display order.
func (l *pickList) visibleRows() []listRow {
	l.refresh()
	out := make([]listRow, len(l.vis))
	for i, vi := range l.vis {
		out[i] = l.rows[vi]
	}
	return out
}

func (l *pickList) cur() (listRow, bool) {
	if l.cursor < 0 || l.cursor >= len(l.vis) {
		return listRow{}, false
	}
	return l.rows[l.vis[l.cursor]], true
}

func (l *pickList) setFilter(f string) {
	l.filter = f
	l.cursor = 0
	if l.refilter != nil {
		l.vis = nil // the best match goes first, not the row that was selected
		l.refilter(f)
		return
	}
	l.refresh()
}

func (l *pickList) move(d int) {
	if n := len(l.vis); n > 0 {
		l.cursor = ((l.cursor+d)%n + n) % n
	}
}

// moveTo puts the cursor on the row with id when it is visible.
func (l *pickList) moveTo(id string) {
	for i, vi := range l.vis {
		if l.rows[vi].ID == id {
			l.cursor = i
			return
		}
	}
}

// key handles cursor movement and filter editing. It reports whether the key
// was one of those.
func (l *pickList) key(k Key) bool {
	switch {
	case k.Is("up"), k.Is("ctrl+p"):
		l.move(-1)
	case k.Is("down"), k.Is("ctrl+n"):
		l.move(1)
	case k.Is("pgup"):
		l.cursor = clamp(l.cursor-8, 0, len(l.vis)-1)
	case k.Is("pgdn"):
		l.cursor = clamp(l.cursor+8, 0, len(l.vis)-1)
	case k.Is("home"):
		l.cursor = 0
	case k.Is("end"):
		l.cursor = clamp(len(l.vis)-1, 0, len(l.vis)-1)
	case k.Is("backspace"):
		if r := []rune(l.filter); len(r) > 0 {
			l.setFilter(string(r[:len(r)-1]))
		}
	case k.Is("ctrl+u"):
		l.setFilter("")
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		l.setFilter(l.filter + strings.ReplaceAll(k.Text, "\n", " "))
	default:
		return false
	}
	return true
}

// mouse handles the wheel and a click. Row 0 of the dialog is the title and row
// 1 the filter line. chosen is true when a row was clicked.
func (l *pickList) mouse(m Mouse) (row listRow, chosen bool) {
	if m.Wheel != 0 {
		l.cursor = clamp(l.cursor+m.Wheel, 0, len(l.vis)-1)
		return listRow{}, false
	}
	i := m.Y - 1 - max(l.searchH, 1)
	if i < 0 || i >= len(l.shown) || l.shown[i] < 0 {
		return listRow{}, false
	}
	l.cursor = l.shown[i]
	return l.cur()
}

func (l *pickList) emptyText() string {
	msg := l.Empty
	if msg == "" {
		msg = "No results"
	}
	if l.filter != "" {
		msg += " for \"" + l.filter + "\""
	}
	return "  " + msg
}

// lines renders the filter line and the visible rows into h lines of width w.
func (l *pickList) lines(w, h int) []string {
	l.refresh()
	type disp struct {
		text    string
		vi      int
		painted bool // a heading the caller painted already
	}
	var all []disp
	cursorLine := 0
	last := ""
	for i, vi := range l.vis {
		r := l.rows[vi]
		if r.Group != last && r.Group != "" {
			if len(all) > 0 {
				all = append(all, disp{"", -1, true}) // a blank row between groups
			}
			head := " " + r.Group
			painted := r.GroupPaint != nil
			if painted {
				head = r.GroupPaint(head)
			}
			all = append(all, disp{head, -1, painted})
		}
		last = r.Group
		if i == l.cursor {
			cursorLine = len(all)
		}
		all = append(all, disp{layoutRow(r, w), i, false})
	}
	st := curStyle()
	var out []string
	l.searchH = 1
	if h >= 8 && w >= 12 {
		ph := l.Placeholder
		if ph == "" {
			ph = "Search"
		}
		out = st.searchBox(l.filter, ph, w)
		l.searchH = len(out)
	} else {
		search := "> " + l.filter
		if l.filter == "" && l.Placeholder != "" {
			search = "> " + l.Placeholder
		}
		out = []string{fit(search, w)}
	}
	l.shown = l.shown[:0]
	if len(all) == 0 {
		return append(out, fit(l.emptyText(), w))
	}
	room := h - l.searchH
	if room < 1 {
		room = 1
	}
	if cursorLine < l.top {
		l.top = cursorLine
	}
	if cursorLine >= l.top+room {
		l.top = cursorLine - room + 1
	}
	if l.top == cursorLine && l.top > 0 && all[l.top-1].vi < 0 {
		l.top--
	}
	if l.top < 0 || l.top >= len(all) {
		l.top = 0
	}
	for i := l.top; i < len(all) && i < l.top+room; i++ {
		d := all[i]
		switch {
		case d.vi < 0:
			if d.painted {
				out = append(out, fit(d.text, w))
			} else {
				out = append(out, st.heading(fit(d.text, w)))
			}
		case d.vi == l.cursor:
			// The leader is written as its key, in the same width.
			out = append(out, st.selectedRow(strings.ReplaceAll(d.text, " <leader>", "  ctrl+x "), w))
		default:
			line := fit(d.text, w)
			if h := l.rows[l.vis[d.vi]].Hint; h != "" && strings.HasSuffix(strings.TrimRight(line, " "), h) {
				t := strings.TrimRight(line, " ")
				// A hint such as `Agent · f2` is a group and a key.
				group, key := "", h
				if i := strings.LastIndex(h, " · "); i >= 0 {
					group, key = h[:i+len(" · ")], h[i+len(" · "):]
				}
				if isKeyHint(key) {
					// A shortcut is drawn as keycaps, still flush right: the
					// chips take cells of the gap before them.
					t = strings.TrimSuffix(t, h)
					caps, cw := st.keycaps(key)
					for extra := cw - render.Width(key); extra > 0 && strings.HasSuffix(t, "  "); extra-- {
						t = t[:len(t)-1]
					}
					line = t + st.paint(tokWeak, group) + caps
				} else {
					line = strings.TrimSuffix(t, h) + st.paint(tokWeak, h)
				}
			}
			out = append(out, line)
		}
		l.shown = append(l.shown, d.vi)
	}
	return out
}

// layoutRow draws "  title      hint" in w cells; a marked row starts with a dot.
func layoutRow(r listRow, w int) string {
	prefix := "  "
	if r.Mark {
		prefix = "● "
	}
	left := prefix + r.Title
	if r.Hint == "" {
		return render.Truncate(left, w)
	}
	hw := render.Width(r.Hint)
	if render.Width(left)+1+hw > w {
		keep := w - hw - 1
		if keep < 4 {
			return render.Truncate(left, w)
		}
		left = render.Truncate(left, keep)
	}
	gap := w - render.Width(left) - hw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + r.Hint
}
