package dialogs

import (
	"sort"
	"strings"
)

// Item is one row of a Select.
type Item struct {
	ID       string
	Title    string
	Hint     string // right-aligned secondary text, such as a shortcut
	Disabled bool
}

// Select is a list with a fuzzy filter. Typing narrows the list, the arrow keys
// move the cursor and enter chooses the item under it.
type Select struct {
	Title string
	Items []Item
	// Empty is shown when no item matches the filter.
	Empty string

	filter string
	cursor int // index into the visible list
	top    int // first visible row of the last render
	rows   int // number of list rows of the last render
	vis    []int
	dirty  bool
}

// NewSelect creates a Select with the cursor on the first item.
func NewSelect(title string, items []Item) *Select {
	s := &Select{Title: title, Items: items, Empty: "No results", dirty: true}
	s.refresh()
	return s
}

// Filter returns the current filter text.
func (s *Select) Filter() string { return s.filter }

// SetFilter replaces the filter text and moves the cursor to the best match.
func (s *Select) SetFilter(f string) {
	s.filter = f
	s.cursor = 0
	s.dirty = true
	s.refresh()
}

// Cursor returns the cursor index within the visible items.
func (s *Select) Cursor() int { return s.cursor }

// SetCursor moves the cursor, clamped to the visible items.
func (s *Select) SetCursor(i int) {
	s.refresh()
	s.cursor = clamp(i, 0, len(s.vis)-1)
}

// Visible returns the items that match the filter, best match first.
func (s *Select) Visible() []Item {
	s.refresh()
	out := make([]Item, len(s.vis))
	for i, ix := range s.vis {
		out[i] = s.Items[ix]
	}
	return out
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Select) refresh() {
	if !s.dirty && s.vis != nil {
		return
	}
	s.dirty = false
	type scored struct{ ix, score int }
	var list []scored
	for i, it := range s.Items {
		sc, ok := Fuzzy(s.filter, it.Title)
		if !ok {
			continue
		}
		list = append(list, scored{i, sc})
	}
	if strings.TrimSpace(s.filter) != "" {
		sort.SliceStable(list, func(a, b int) bool { return list[a].score > list[b].score })
	}
	s.vis = s.vis[:0]
	for _, e := range list {
		s.vis = append(s.vis, e.ix)
	}
	s.cursor = clamp(s.cursor, 0, len(s.vis)-1)
}

func (s *Select) move(d int) {
	s.refresh()
	if n := len(s.vis); n > 0 {
		s.cursor = ((s.cursor+d)%n + n) % n
	}
}

// Key implements Dialog.
func (s *Select) Key(k Key) Result {
	s.refresh()
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		return s.choose()
	case k.Is("up"), k.Is("ctrl+p"):
		s.move(-1)
	case k.Is("down"), k.Is("ctrl+n"):
		s.move(1)
	case k.Is("pgup"):
		s.SetCursor(s.cursor - maxInt(s.rows, 1))
	case k.Is("pgdn"):
		s.SetCursor(s.cursor + maxInt(s.rows, 1))
	case k.Is("home"):
		s.SetCursor(0)
	case k.Is("end"):
		s.SetCursor(len(s.vis) - 1)
	case k.Is("backspace"):
		if r := []rune(s.filter); len(r) > 0 {
			s.SetFilter(string(r[:len(r)-1]))
		}
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		s.SetFilter(s.filter + k.Text)
	}
	return Result{}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (s *Select) choose() Result {
	if s.cursor < 0 || s.cursor >= len(s.vis) {
		return Result{}
	}
	it := s.Items[s.vis[s.cursor]]
	if it.Disabled {
		return Result{}
	}
	return Result{Done: true, Accepted: true, Value: it.ID}
}

// Mouse implements MouseHandler. A click chooses the row under the pointer, the
// wheel moves the cursor. Row 0 is the title and row 1 the filter line.
func (s *Select) Mouse(m Mouse) Result {
	s.refresh()
	if m.Wheel != 0 {
		s.SetCursor(s.cursor + m.Wheel)
		return Result{}
	}
	row := m.Y - 2
	if row < 0 || row >= s.rows {
		return Result{}
	}
	ix := s.top + row
	if ix >= len(s.vis) {
		return Result{}
	}
	s.cursor = ix
	return s.choose()
}

// Render implements Dialog.
func (s *Select) Render(w, h int) []string {
	s.refresh()
	rows := h - 3 // title, filter, hint
	if rows < 1 {
		rows = 1
	}
	s.rows = rows
	if s.cursor < s.top {
		s.top = s.cursor
	}
	if s.cursor >= s.top+rows {
		s.top = s.cursor - rows + 1
	}
	if s.top < 0 || s.top > len(s.vis) {
		s.top = 0
	}
	body := []string{fit("> "+s.filter, w)}
	if len(s.vis) == 0 {
		body = append(body, fit("  "+s.Empty, w))
	}
	for i := s.top; i < len(s.vis) && i < s.top+rows; i++ {
		it := s.Items[s.vis[i]]
		line := rowText(it, w)
		if i == s.cursor {
			line = selected(line, w)
		} else {
			line = fit(line, w)
		}
		body = append(body, line)
	}
	return frame(s.Title, body, "enter select  esc cancel", w, h)
}

func rowText(it Item, w int) string {
	left := "  " + it.Title
	if it.Hint == "" {
		return left
	}
	gap := w - len([]rune(left)) - len([]rune(it.Hint))
	if gap < 1 {
		return left
	}
	return left + strings.Repeat(" ", gap) + it.Hint
}
