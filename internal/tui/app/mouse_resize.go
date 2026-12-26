package app

import (
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// The Pane_Handle of the docked sidebar (Requirements 22.46 to 22.50). The
// handle is a drag on the left press, the motion and the release of the
// pointer, so it reads the raw mouse messages, as the Scrollbar drag does. The
// width lives here because the root reads the mouse and the Session_View reads
// the width (session.RegisterSidebarWidth), and the view cannot be imported.

// SidebarDockCols is the width of the route area from which the sidebar is
// docked. The Session_View checks that it equals its own SidebarMinCols.
const SidebarDockCols = 100

// sidebarHandleCells is the width of the click target of the Pane_Handle: the
// edge cell and the last column of the sidebar.
const sidebarHandleCells = 2

// paneDrag is the state machine of one drag. It holds no clock and no I/O, so a
// test drives it with events.
type paneDrag struct {
	width     int  // width in effect, 0 for the default
	dragging  bool // the left button is down on the handle
	moved     bool // the pointer moved since the press
	pressX    int
	grab      int // pointer column minus edge column at the press
	lastPress time.Time
	lastSet   bool // a press happened and nothing moved since
}

// press starts a drag at screen column x, where the edge of the sidebar is at
// column edge. It reports reset=true when this press and the one before were
// less than prefs.SidebarDoublePress apart with no motion between them; the
// width is then back to the default.
func (d *paneDrag) press(x, edge int, now time.Time) (reset bool) {
	if d.lastSet && now.Sub(d.lastPress) <= prefs.SidebarDoublePress {
		*d = paneDrag{width: prefs.SidebarDefaultWidth}
		return true
	}
	d.dragging, d.moved = true, false
	d.pressX, d.grab = x, x-edge
	d.lastPress, d.lastSet = now, true
	return false
}

// motion moves the drag to screen column x. ox is the screen column of the
// route area and total its width. It reports whether the width changed.
func (d *paneDrag) motion(x, ox, total int) bool {
	if !d.dragging {
		return false
	}
	if x != d.pressX {
		d.moved, d.lastSet = true, false
	}
	w := prefs.ClampSidebar(x-d.grab-ox, total)
	changed := w != d.width
	d.width = w
	return changed
}

// release ends the drag and reports whether the width must be saved: only when
// the pointer moved.
func (d *paneDrag) release() (commit bool) {
	if !d.dragging {
		return false
	}
	commit = d.moved
	d.dragging, d.moved = false, false
	return commit
}

var sbl = struct {
	mu    sync.Mutex
	d     paneDrag
	hover bool
	files *statefiles.Store
}{}

// SetLayoutStore tells the root where layout.json lives and loads the saved
// sidebar width from it. The Session_View calls it with its state store. A
// drag under way keeps its width.
func SetLayoutStore(s *statefiles.Store) {
	sbl.mu.Lock()
	defer sbl.mu.Unlock()
	if s == sbl.files {
		return
	}
	sbl.files = s
	if s != nil && !sbl.d.dragging {
		sbl.d.width = s.LoadLayout().SidebarWidth
	}
}

// SetSidebarWidth sets the width in effect without saving it; 0 is the
// default. It is for the start-up and for tests.
func SetSidebarWidth(w int) {
	sbl.mu.Lock()
	defer sbl.mu.Unlock()
	sbl.d.width = max(w, 0)
}

// SidebarWidthFor is the width of the docked sidebar in a route area total
// cells wide: the saved or dragged width, re-clamped to the range of that
// width without writing the file (Requirement 22.49). It is 0, the default,
// below SidebarDockCols, where the overlay sidebar is drawn.
func SidebarWidthFor(total int) int {
	if total < SidebarDockCols {
		return 0
	}
	sbl.mu.Lock()
	w := sbl.d.width
	sbl.mu.Unlock()
	if w <= 0 {
		w = prefs.SidebarDefaultWidth
	}
	return prefs.ClampSidebar(w, total)
}

// SidebarHandleActive reports whether the pointer is over the Pane_Handle or a
// drag is under way, for the color of the handle (Requirements 22.46, 22.50).
func SidebarHandleActive() bool {
	sbl.mu.Lock()
	defer sbl.mu.Unlock()
	return sbl.hover || sbl.d.dragging
}

// SidebarDragging reports whether a drag of the Pane_Handle is under way.
func SidebarDragging() bool {
	sbl.mu.Lock()
	defer sbl.mu.Unlock()
	return sbl.d.dragging
}

func init() {
	// Before the click, the drag selection and the Scrollbar (priorities 10 and
	// 20), so that a press on the handle starts no selection.
	RegisterMsgHandler("mouse_resize", 5, mouseResize)
}

// sidebarGeom returns the screen column of the route area, its width, the
// screen column of the sidebar edge and the screen rows of the sidebar, for a
// docked sidebar of the Session_View.
func (m *Model) sidebarGeom() (ox, total, edge, y0, y1 int, ok bool) {
	if m.st.Route.Kind != store.RouteSession {
		return 0, 0, 0, 0, 0, false
	}
	lay := m.layout()
	_, in := m.placeStrips(lay.Body.W, lay.Body.H)
	if in.W < SidebarDockCols {
		return 0, 0, 0, 0, 0, false
	}
	for _, p := range m.screenPanes(lay) {
		if p.Pane == PaneSidebar {
			ox, _ = m.routeOrigin(lay)
			return ox, in.W, p.Edge, p.Rect.Y, p.Rect.Y + p.Rect.H, true
		}
	}
	return 0, 0, 0, 0, 0, false
}

// nearHandle is a cheap test, without asking the view for its panes (which
// recomputes its layout), that the screen column x can be on the handle of a
// docked sidebar. A false answer means the event is not for the handle.
func (m *Model) nearHandle(x int) bool {
	if m.st.Route.Kind != store.RouteSession {
		return false
	}
	lay := m.layout()
	_, in := m.placeStrips(lay.Body.W, lay.Body.H)
	if in.W < SidebarDockCols {
		return false
	}
	ox, _ := m.routeOrigin(lay)
	edge := ox + SidebarWidthFor(in.W)
	return x > edge-sidebarHandleCells && x <= edge
}

// onHandle reports whether the screen cell (x, y) is on the Pane_Handle.
func onHandle(x, y, edge, y0, y1 int) bool {
	return y >= y0 && y < y1 && x > edge-sidebarHandleCells && x <= edge
}

func mouseResize(m *Model, _ Env, msg any) (Outcome, bool) {
	switch e := msg.(type) {
	case tea.MouseClickMsg:
		mm := tea.Mouse(e)
		if mm.Button != tea.MouseLeft || mm.Mod != 0 || !m.MouseWanted() {
			return Outcome{}, false
		}
		if !m.nearHandle(mm.X) {
			return Outcome{}, false
		}
		_, _, edge, y0, y1, ok := m.sidebarGeom()
		if !ok || !onHandle(mm.X, mm.Y, edge, y0, y1) {
			return Outcome{}, false
		}
		sbl.mu.Lock()
		reset := sbl.d.press(mm.X, edge, m.now())
		files := sbl.files
		sbl.mu.Unlock()
		if reset && files != nil {
			files.SaveLayout(statefiles.Layout{SidebarWidth: prefs.SidebarDefaultWidth})
		}
		return Outcome{}, true
	case tea.MouseMotionMsg:
		mm := tea.Mouse(e)
		sbl.mu.Lock()
		dragging := sbl.d.dragging
		sbl.mu.Unlock()
		if dragging {
			if mm.Button != tea.MouseLeft {
				// The release was lost (the pointer left the terminal): end the drag.
				sbl.mu.Lock()
				sbl.d.release()
				sbl.mu.Unlock()
				return Outcome{}, false
			}
			ox, total, _, _, _, ok := m.sidebarGeom()
			if !ok {
				sbl.mu.Lock()
				sbl.d.release()
				sbl.mu.Unlock()
				return Outcome{}, true
			}
			sbl.mu.Lock()
			sbl.d.motion(mm.X, ox, total)
			sbl.mu.Unlock()
			return Outcome{}, true
		}
		hover := false
		if m.MouseWanted() && m.nearHandle(mm.X) {
			if _, _, edge, y0, y1, ok := m.sidebarGeom(); ok {
				hover = onHandle(mm.X, mm.Y, edge, y0, y1)
			}
		}
		sbl.mu.Lock()
		sbl.hover = hover
		sbl.mu.Unlock()
		return Outcome{}, false
	case tea.MouseReleaseMsg:
		sbl.mu.Lock()
		was := sbl.d.dragging
		commit := sbl.d.release()
		w, files := sbl.d.width, sbl.files
		sbl.mu.Unlock()
		if !was {
			return Outcome{}, false
		}
		if commit && files != nil {
			files.SaveLayout(statefiles.Layout{SidebarWidth: w})
		}
		return Outcome{}, true
	}
	return Outcome{}, false
}
