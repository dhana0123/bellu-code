package app

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// MaxClosedTabs is how many closed Session_Tabs the reopen command remembers
// (Requirement 20.40).
const MaxClosedTabs = 10

// MaxTabSlot is the highest tab number with a Leader_Key shortcut.
const MaxTabSlot = 10

// Tabs is the ordered list of open Session_Tabs (Requirements 20.35 to 20.40).
// Items holds session ids. Active indexes Items and is -1 only while Items is
// empty. Closed is the reopen stack, most recently closed last.
type Tabs struct {
	Items  []string
	Active int
	Closed []string
}

// NewTabs returns an empty Tabs.
func NewTabs() Tabs { return Tabs{Active: -1} }

// ActiveID returns the active session id, or "" when no tab is open.
func (t Tabs) ActiveID() string {
	if t.Active < 0 || t.Active >= len(t.Items) {
		return ""
	}
	return t.Items[t.Active]
}

func (t Tabs) index(id string) int {
	for i, v := range t.Items {
		if v == id {
			return i
		}
	}
	return -1
}

// Open activates the tab of id and appends it when it is not open yet.
func (t *Tabs) Open(id string) {
	if id == "" {
		return
	}
	if i := t.index(id); i >= 0 {
		t.Active = i
		return
	}
	t.Items = append(t.Items, id)
	t.Active = len(t.Items) - 1
}

// Slot returns the session id of tab number n (1-based). ok is false when no
// tab has that number.
func (t Tabs) Slot(n int) (string, bool) {
	if n < 1 || n > len(t.Items) {
		return "", false
	}
	return t.Items[n-1], true
}

// Activate makes tab number n active. It changes nothing and reports false
// when no tab has that number.
func (t *Tabs) Activate(n int) bool {
	if _, ok := t.Slot(n); !ok {
		return false
	}
	t.Active = n - 1
	return true
}

// Step activates the following (d > 0) or preceding (d < 0) tab, wrapping at
// the ends. It reports false when no tab is open.
func (t *Tabs) Step(d int) bool {
	n := len(t.Items)
	if n == 0 {
		return false
	}
	cur := max(t.Active, 0)
	if d >= 0 {
		t.Active = (cur + 1) % n
	} else {
		t.Active = (cur - 1 + n) % n
	}
	return true
}

// Close closes the active tab and pushes it on the reopen stack. The tab that
// was to its right becomes active, else the one to its left. ok is false when
// no tab is open.
func (t *Tabs) Close() (closed string, ok bool) {
	closed = t.ActiveID()
	if closed == "" {
		return "", false
	}
	i := t.Active
	t.Items = append(append([]string(nil), t.Items[:i]...), t.Items[i+1:]...)
	switch {
	case len(t.Items) == 0:
		t.Active = -1
	case i >= len(t.Items):
		t.Active = len(t.Items) - 1
	}
	t.Closed = append(t.Closed, closed)
	if len(t.Closed) > MaxClosedTabs {
		t.Closed = append([]string(nil), t.Closed[len(t.Closed)-MaxClosedTabs:]...)
	}
	return closed, true
}

// Reopen opens the most recently closed tab again and makes it active. Closed
// sessions that are open again in the meantime are skipped.
func (t *Tabs) Reopen() (string, bool) {
	for len(t.Closed) > 0 {
		id := t.Closed[len(t.Closed)-1]
		t.Closed = t.Closed[:len(t.Closed)-1]
		if t.index(id) >= 0 {
			continue
		}
		t.Open(id)
		return id, true
	}
	return "", false
}

// tabSlot returns the number of a tab slot action.
func tabSlot(a string) (int, bool) {
	rest, ok := strings.CutPrefix(a, "tab.slot_")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil && n >= 1 && n <= MaxTabSlot
}

// tabLabel is the title shown on a tab.
func tabLabel(st store.State, id string) string {
	if ss := st.Sessions[id]; ss != nil && strings.TrimSpace(ss.Meta.Title) != "" {
		return ss.Meta.Title
	}
	for _, s := range st.SessionList {
		if s.ID == id && strings.TrimSpace(s.Title) != "" {
			return s.Title
		}
	}
	return id
}

// TabSpan is the cells of one tab in the strip: cells X0 up to X1 show the
// tab at Index of the open tabs.
type TabSpan struct {
	Index, X0, X1 int
	Close         int // cell of the × close button of the tab
}

// ShortTitle drops the creation time of an untitled session: "New session -
// 2026-12-29T05:07:28Z" shows as "New session".
func ShortTitle(l string) string {
	if strings.HasPrefix(l, "New session - ") || strings.HasPrefix(l, "New session – ") {
		return "New session"
	}
	return l
}

// TabStrip draws the Session_Tab strip in one row of w cells.
func TabStrip(t Tabs, st store.State, w int) string {
	s, _ := TabStripSpans(t, st, w)
	return s
}

// TabStripSpans draws the strip and returns where each tab is. The active tab
// is drawn in the strong text with a primary bar before it, the others in the
// weak text, with a thin separator between tabs. When the tabs do not fit, the
// labels shrink and then tabs scroll out at the left so the active one stays
// visible (Requirement 20.35).
func TabStripSpans(t Tabs, st store.State, w int) (string, []TabSpan) {
	t = scopedTabs(t, st)
	if len(t.Items) == 0 || w <= 0 {
		return "", nil
	}
	th := st.Theme.Colors
	type cellT struct{ plain, styled string }
	// Each tab has two cells of padding on each side. The active tab is a
	// gray card with the primary bar at its left edge; the others are plain.
	cell := func(i, lw int) cellT {
		l := ShortTitle(strings.ReplaceAll(tabLabel(st, t.Items[i]), "\n", " "))
		head := tabHead(st, t.Items[i], i)
		label := render.Truncate(l, lw)
		badge := tabBadge(st, t.Items[i])
		plain := "  " + head + " " + label + badge + "  ×  "
		if i == t.Active {
			bg := BGIn(th, "surface-raised-base")
			keep := func(x string) string { return strings.ReplaceAll(x, "\x1b[0m", "\x1b[0m"+bg) }
			body := keep(PaintIn(th, "primary", "▎")) + " " + "\x1b[1m" + keep(head) + " " + keep(PaintIn(th, "text-strong", label)) + "\x1b[22m" + keep(badge) + "  " + keep(PaintIn(th, "text-weak", "×")) + "  "
			return cellT{"▎ " + plain[2:], bg + body + "\x1b[0m"}
		}
		return cellT{plain, "  " + head + " " + PaintIn(th, "text-weak", label) + badge + "  " + PaintIn(th, "text-weaker", "×") + "  "}
	}
	sep, sepStyled := " ", " "
	build := func(from, lw int) (string, int, []TabSpan) {
		var b strings.Builder
		x := 0
		var spans []TabSpan
		for i := from; i < len(t.Items); i++ {
			if i > from {
				b.WriteString(sepStyled)
				x += render.Width(sep)
			}
			c := cell(i, lw)
			cw := render.Width(c.plain)
			spans = append(spans, TabSpan{Index: i, X0: x, X1: x + cw, Close: x + cw - 3})
			b.WriteString(c.styled)
			x += cw
		}
		return b.String(), x, spans
	}
	for _, lw := range []int{24, 18, 14, 10} {
		if s, n, sp := build(0, lw); n <= w {
			return s, sp
		}
	}
	for from := 1; from <= t.Active; from++ {
		if s, n, sp := build(from, 10); n <= w {
			return s, sp
		}
	}
	s, _, sp := build(max(t.Active, 0), 10)
	return render.Truncate(s, w), sp
}
