package timeline

import "github.com/dhana0123/bellu-code/internal/tui/store"

// ScrollAction is a scroll shortcut.
type ScrollAction int

// Scroll actions.
const (
	PageUp ScrollAction = iota
	PageDown
	HalfPageUp
	HalfPageDown
	First
	Last
	// LineUp and LineDown scroll by exactly one line.
	LineUp
	LineDown
)

// Layout holds row ids and heights with prefix sums.
type Layout struct {
	ids []string
	idx map[string]int
	fw  *Fenwick
}

// NewLayout builds a layout from row ids and their heights.
func NewLayout(ids []string, heights []int) *Layout {
	l := &Layout{ids: append([]string(nil), ids...), idx: make(map[string]int, len(ids)), fw: NewFenwick(heights)}
	for i, id := range ids {
		l.idx[id] = i
	}
	return l
}

// Total is the number of lines of all rows.
func (l *Layout) Total() int { return l.fw.Total() }

// Len is the number of rows.
func (l *Layout) Len() int { return len(l.ids) }

// SetHeight updates one row height in O(log n). It reports whether id exists.
func (l *Layout) SetHeight(id string, h int) bool {
	i, ok := l.idx[id]
	if ok {
		l.fw.Set(i, h)
	}
	return ok
}

// Top returns the first line of row id.
func (l *Layout) Top(id string) (int, bool) {
	i, ok := l.idx[id]
	if !ok {
		return 0, false
	}
	return l.fw.Prefix(i), true
}

func maxOffset(total, viewport int) int {
	if m := total - viewport; m > 0 {
		return m
	}
	return 0
}

// Offset returns the top visible line for st, clamped to [0, total-viewport].
// A pinned state is at the bottom. An anchor row that no longer exists falls
// back to the top.
func (l *Layout) Offset(st store.ScrollState, viewport int) int {
	hi := maxOffset(l.Total(), viewport)
	if st.Pinned {
		return hi
	}
	top, ok := l.Top(st.AnchorRow)
	if !ok {
		return 0
	}
	return clamp(top+st.AnchorLine, 0, hi)
}

// StateAt builds a scroll state whose top visible line is off. Reaching the
// bottom pins the state and clears the new-content indicator.
func (l *Layout) StateAt(off, viewport int, prev store.ScrollState) store.ScrollState {
	hi := maxOffset(l.Total(), viewport)
	off = clamp(off, 0, hi)
	if off >= hi {
		return store.ScrollState{Pinned: true}
	}
	i, line, ok := l.fw.Locate(off)
	if !ok {
		return store.ScrollState{Pinned: true}
	}
	return store.ScrollState{AnchorRow: l.ids[i], AnchorLine: line, NewBelow: prev.NewBelow}
}

// Scroll applies a shortcut. The result never scrolls past the first or last
// line.
func Scroll(l *Layout, st store.ScrollState, viewport int, a ScrollAction) store.ScrollState {
	if viewport < 1 {
		viewport = 1
	}
	cur := l.Offset(st, viewport)
	half := viewport / 2
	if half < 1 {
		half = 1
	}
	switch a {
	case PageUp:
		cur -= viewport
	case PageDown:
		cur += viewport
	case HalfPageUp:
		cur -= half
	case HalfPageDown:
		cur += half
	case LineUp:
		cur--
	case LineDown:
		cur++
	case First:
		cur = 0
	case Last:
		cur = maxOffset(l.Total(), viewport)
	}
	return l.StateAt(cur, viewport, st)
}

// NoteNewContent marks that content arrived below. When the user is scrolled
// up the indicator turns on; the anchor stays fixed so the first visible line
// does not move.
func NoteNewContent(st store.ScrollState) store.ScrollState {
	if !st.Pinned {
		st.NewBelow = true
	}
	return st
}

// VisibleRange returns the half-open row index range to render for the
// viewport at offset off, with one screen of overscan above and below.
func (l *Layout) VisibleRange(off, viewport int) (first, last int) {
	n := l.Len()
	if n == 0 {
		return 0, 0
	}
	lo := clamp(off-viewport, 0, l.Total())
	hi := off + 2*viewport
	first, _, ok := l.fw.Locate(lo)
	if !ok {
		first = n - 1
	}
	if hi >= l.Total() {
		return first, n
	}
	last, _, _ = l.fw.Locate(hi - 1)
	return first, last + 1
}

// Window renders the rows in the overscan range through the cache, updates
// the layout with the measured heights, and returns the visible lines
// (exactly the viewport slice, shorter when content is shorter).
// rows must match the layout ids in order.
func (l *Layout) Window(c *RenderCache, fn RenderFunc, rows []Row, ex store.ExpandState, themeID string, width int, st store.ScrollState, viewport int) []string {
	if len(rows) != l.Len() {
		return nil
	}
	off := l.Offset(st, viewport)
	first, last := l.VisibleRange(off, viewport)
	for i := first; i < last; i++ {
		lines := c.Render(fn, rows[i], width, themeID, FlagsFor(ex, rows[i]))
		l.SetHeight(rows[i].ID, len(lines))
	}
	// Heights above may have changed; recompute for the final offset.
	off = l.Offset(st, viewport)
	var out []string
	pos := l.fw.Prefix(first)
	for i := first; i < last; i++ {
		lines := c.Render(fn, rows[i], width, themeID, FlagsFor(ex, rows[i]))
		for j, ln := range lines {
			if y := pos + j; y >= off && y < off+viewport {
				out = append(out, ln)
			}
		}
		pos += len(lines)
	}
	return out
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// RowAt returns the index of the row that contains line offset off.
func (l *Layout) RowAt(off int) (int, bool) {
	i, _, ok := l.fw.Locate(off)
	return i, ok
}

// ID returns the id of row i.
func (l *Layout) ID(i int) string {
	if i < 0 || i >= len(l.ids) {
		return ""
	}
	return l.ids[i]
}
