package session

import (
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/app"
)

// DefaultSidebarWidth is the width of the docked sidebar when nothing
// registered another one (Requirement 22.48).
const DefaultSidebarWidth = sidebarWidth

// ---- sidebar width ----

// SidebarWidthFunc returns the sidebar width for a terminal total cells wide.
// A value of 0 or less means the default. The result is limited to 1 and
// total-2, so the sidebar, its edge and one column of main area always fit.
type SidebarWidthFunc func(env app.Env, total int) int

var widthFn struct {
	mu sync.RWMutex
	fn SidebarWidthFunc
}

// RegisterSidebarWidth sets the function that gives the sidebar width. Only one
// can be registered; a second call or a nil function panics. Call it from an
// init function.
func RegisterSidebarWidth(fn SidebarWidthFunc) {
	if fn == nil {
		panic("session: RegisterSidebarWidth: nil function")
	}
	widthFn.mu.Lock()
	defer widthFn.mu.Unlock()
	if widthFn.fn != nil {
		panic("session: RegisterSidebarWidth: already registered")
	}
	widthFn.fn = fn
}

// SidebarWidth is the width of the docked sidebar in a terminal total cells
// wide: DefaultSidebarWidth until a SidebarWidthFunc is registered. Render and
// Panes both read it, and the overlay sidebar is 4 cells wider.
func SidebarWidth(env app.Env, total int) int {
	widthFn.mu.RLock()
	fn := widthFn.fn
	widthFn.mu.RUnlock()
	w := DefaultSidebarWidth
	if fn != nil {
		if x := fn(env, total); x > 0 {
			w = x
		}
	}
	if total > 0 {
		w = min(w, max(total-2, 1))
	}
	return max(w, 1)
}

// ---- sidebar edge ----

// SidebarEdgeFunc returns the cell drawn between the sidebar and the main
// column, painted. An empty result keeps the default `│`.
type SidebarEdgeFunc func(env app.Env) string

var edgeFn struct {
	mu sync.RWMutex
	fn SidebarEdgeFunc
}

// RegisterSidebarEdge sets the function that draws the edge cell, for the
// Pane_Handle. Only one can be registered; a second call or a nil function
// panics. Call it from an init function.
func RegisterSidebarEdge(fn SidebarEdgeFunc) {
	if fn == nil {
		panic("session: RegisterSidebarEdge: nil function")
	}
	edgeFn.mu.Lock()
	defer edgeFn.mu.Unlock()
	if edgeFn.fn != nil {
		panic("session: RegisterSidebarEdge: already registered")
	}
	edgeFn.fn = fn
}

func sidebarEdge(env app.Env) string {
	edgeFn.mu.RLock()
	fn := edgeFn.fn
	edgeFn.mu.RUnlock()
	if fn != nil {
		if s := fn(env); s != "" {
			return s
		}
	}
	return "│"
}

// ---- columns beside the Timeline ----

// BodyColumns is what a body decorator reserves beside the Timeline.
type BodyColumns struct {
	// Right is the number of columns reserved at the right edge of the
	// Timeline area. The Timeline is drawn Right cells narrower.
	Right int
	// Paint returns the cells of those columns for each of rows Timeline rows,
	// each exactly Right cells wide. nil or a short result draws blanks.
	Paint func(rows int) []string
}

// BodyDecorator reserves columns beside the Timeline of session id, whose area
// is w cells wide and h rows high before any reservation. It returns nil to
// reserve nothing. It is called by Render and by Panes in every frame, so it
// must be cheap and must not change what it reads.
type BodyDecorator func(v *View, env app.Env, id string, w, h int) *BodyColumns

// ComposerRowsFunc returns rows drawn above the Composer (and below the find
// bar), each at most w cells wide; nil for none. Render and Panes both count
// them.
type ComposerRowsFunc func(v *View, env app.Env, id string, w int) []string

// SidebarFooterFunc returns rows pinned at the bottom of the sidebar of session
// id, w cells wide and h rows high. The sections scroll above them. Rows beyond
// h-1 are dropped; nil for none.
type SidebarFooterFunc func(v *View, env app.Env, id string, w, h int) []string

var bodyReg = struct {
	mu      sync.RWMutex
	body    []BodyDecorator
	rows    []ComposerRowsFunc
	footers []SidebarFooterFunc
}{}

// RegisterBodyDecorator adds a decorator, in registration order. It panics on a
// nil function. Call it from an init function.
func RegisterBodyDecorator(fn BodyDecorator) {
	if fn == nil {
		panic("session: RegisterBodyDecorator: nil function")
	}
	bodyReg.mu.Lock()
	defer bodyReg.mu.Unlock()
	bodyReg.body = append(bodyReg.body, fn)
}

// RegisterComposerRows adds a source of rows above the Composer, in
// registration order. It panics on a nil function. Call it from an init function.
func RegisterComposerRows(fn ComposerRowsFunc) {
	if fn == nil {
		panic("session: RegisterComposerRows: nil function")
	}
	bodyReg.mu.Lock()
	defer bodyReg.mu.Unlock()
	bodyReg.rows = append(bodyReg.rows, fn)
}

// RegisterSidebarFooter adds a source of pinned sidebar rows, in registration
// order. It panics on a nil function. Call it from an init function.
func RegisterSidebarFooter(fn SidebarFooterFunc) {
	if fn == nil {
		panic("session: RegisterSidebarFooter: nil function")
	}
	bodyReg.mu.Lock()
	defer bodyReg.mu.Unlock()
	bodyReg.footers = append(bodyReg.footers, fn)
}

// bodyColumns returns the reserved width and the painters of the decorators.
// The width is limited so one column of Timeline stays.
func (v *View) bodyColumns(env app.Env, id string, w, h int) (right int, cols []*BodyColumns) {
	bodyReg.mu.RLock()
	list := bodyReg.body
	bodyReg.mu.RUnlock()
	for _, fn := range list {
		c := fn(v, env, id, w, h)
		if c == nil || c.Right <= 0 || right+c.Right > w-1 {
			continue
		}
		right += c.Right
		cols = append(cols, c)
	}
	return right, cols
}

// withColumns appends the reserved columns to the Timeline lines body, which
// was drawn w-right cells wide, and pads it to rows lines.
func withColumns(body []string, cols []*BodyColumns, w, right, rows int) []string {
	painted := make([][]string, len(cols))
	for i, c := range cols {
		if c.Paint != nil {
			painted[i] = c.Paint(rows)
		}
	}
	out := make([]string, rows)
	for r := range out {
		l := ""
		if r < len(body) {
			l = body[r]
		}
		l = padRight(l, w-right)
		for i, c := range cols {
			cell := ""
			if r < len(painted[i]) {
				cell = padRight(painted[i][r], c.Right)
			} else {
				cell = padRight("", c.Right)
			}
			l += cell
		}
		out[r] = l
	}
	return out
}

// extraComposerRows returns the rows of the registered sources.
func (v *View) extraComposerRows(env app.Env, id string, w int) []string {
	bodyReg.mu.RLock()
	list := bodyReg.rows
	bodyReg.mu.RUnlock()
	var out []string
	for _, fn := range list {
		for _, l := range fn(v, env, id, w) {
			out = append(out, l)
		}
	}
	return out
}

// sidebarFooter returns the pinned rows of the registered sources, at most h-1.
func (v *View) sidebarFooter(env app.Env, id string, w, h int) []string {
	bodyReg.mu.RLock()
	list := bodyReg.footers
	bodyReg.mu.RUnlock()
	var out []string
	for _, fn := range list {
		out = append(out, fn(v, env, id, w, h)...)
	}
	if len(out) > h-1 {
		out = out[:max(h-1, 0)]
	}
	return out
}
