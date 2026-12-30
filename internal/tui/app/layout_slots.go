package app

import (
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Layout slots let a feature add chrome around the route body, draw over it
// and claim mouse regions without editing the root. Slots are process-wide,
// mutex protected and ordered by priority (lower first), then name. Registering
// the same name twice in one kind of slot panics. With no slot registered the
// body, the frame and the mouse routing are unchanged.

// StripPos is where a strip sits relative to the route body.
type StripPos int

// Strip positions. Top and bottom strips are full-width rows; a side strip is
// a column on the left. Several strips of one position stack in slot order,
// from the outer edge inwards.
const (
	StripTop StripPos = iota
	StripBottom
	StripSide
)

// Strip is one band of chrome. Size returns the rows (top, bottom) or columns
// (side) it needs for a body of w x h cells; 0 hides the strip. Render returns
// exactly the cells of the band: for a top or bottom strip, rows rows of w
// cells (w x size); for a side strip, h rows of size cells. The root pads and
// truncates what it returns.
type Strip struct {
	Size   func(env Env, w, h int) int
	Render func(env Env, w, h int) []string
}

// Overlay draws over the finished body rows (after the dialog, the toasts and
// the which-key panel). rows has lay.Body.H rows of lay.Body.W cells and the
// overlay edits it in place.
type Overlay func(env Env, lay Layout, rows []string)

// HitRegion claims a mouse event in screen coordinates (0,0 is the top-left
// cell of the screen). It runs only while no dialog is open. The first region
// that reports handled=true wins and the event goes no further.
type HitRegion func(m *Model, env Env, lay Layout, ev dialogs.Mouse) (out Outcome, handled bool)

type slotEntry[T any] struct {
	name     string
	priority int
	pos      StripPos
	v        T
}

type slotList[T any] struct {
	mu   sync.RWMutex
	list []slotEntry[T]
}

func (l *slotList[T]) add(kind, name string, priority int, pos StripPos, v T, nilv bool) {
	if strings.TrimSpace(name) == "" || nilv {
		panic("app: " + kind + ": needs a name and a function")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.list {
		if e.name == name {
			panic("app: " + kind + ": duplicate slot " + name)
		}
	}
	l.list = append(l.list, slotEntry[T]{name, priority, pos, v})
	sort.SliceStable(l.list, func(i, j int) bool {
		a, b := l.list[i], l.list[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.name < b.name
	})
}

func (l *slotList[T]) snapshot() []slotEntry[T] {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.list
}

var (
	strips  slotList[Strip]
	overlay slotList[Overlay]
	hits    slotList[HitRegion]
)

// AddStrip registers a strip at pos. It panics on an empty or duplicate name or
// a strip without Size and Render.
func AddStrip(pos StripPos, name string, priority int, s Strip) {
	strips.add("AddStrip", name, priority, pos, s, s.Size == nil || s.Render == nil)
}

// AddOverlay registers an overlay. It panics on an empty or duplicate name or a
// nil function.
func AddOverlay(name string, priority int, fn Overlay) {
	overlay.add("AddOverlay", name, priority, 0, fn, fn == nil)
}

// AddHitRegion registers a mouse region. It panics on an empty or duplicate
// name or a nil function.
func AddHitRegion(name string, priority int, fn HitRegion) {
	hits.add("AddHitRegion", name, priority, 0, fn, fn == nil)
}

// placedStrip is a strip with the cells it takes, relative to the body.
type placedStrip struct {
	s    Strip
	rect Rect
	pos  StripPos
}

// placeStrips fits the strips into a w x h body. A strip that would leave the
// route less than one row or column is dropped.
func (m *Model) placeStrips(w, h int) (placed []placedStrip, inner Rect) {
	list := strips.snapshot()
	inner = Rect{0, 0, w, h}
	if len(list) == 0 || m.fullBody() {
		return nil, inner
	}
	env := m.env()
	top, bottom, left := 0, 0, 0
	for _, pass := range []StripPos{StripTop, StripBottom, StripSide} {
		for _, e := range list {
			if e.pos != pass {
				continue
			}
			n := e.v.Size(env, w, h)
			if n <= 0 {
				continue
			}
			switch pass {
			case StripTop:
				if top+bottom+n >= h {
					continue
				}
				placed = append(placed, placedStrip{e.v, Rect{0, top, w, n}, pass})
				top += n
			case StripBottom:
				if top+bottom+n >= h {
					continue
				}
				placed = append(placed, placedStrip{e.v, Rect{0, 0, w, n}, pass}) // y fixed below
				bottom += n
			case StripSide:
				if left+n >= w {
					continue
				}
				placed = append(placed, placedStrip{e.v, Rect{left, 0, n, 0}, pass}) // y, h fixed below
				left += n
			}
		}
	}
	inner = Rect{left, top, w - left, h - top - bottom}
	y := h - bottom
	for i := range placed {
		switch placed[i].pos {
		case StripBottom:
			placed[i].rect.Y = y
			y += placed[i].rect.H
		case StripSide:
			placed[i].rect.Y, placed[i].rect.H = top, inner.H
		}
	}
	return placed, inner
}

// composeSlots draws the route with the registered strips around it. inner
// draws the route for the cells left by the strips.
func (m *Model) composeSlots(w, h int, inner func(w, h int) []string) []string {
	placed, in := m.placeStrips(w, h)
	if len(placed) == 0 {
		return inner(w, h)
	}
	env := m.env()
	rows := make([]string, h)
	body := normalize(inner(in.W, in.H), in.W, in.H)
	for y := range body {
		rows[in.Y+y] = padTo(body[y], in.W)
	}
	// A left strip is prepended, so walk backwards to leave the first outermost.
	for i := len(placed) - 1; i >= 0; i-- {
		p := placed[i]
		cells := normalize(p.s.Render(env, p.rect.W, p.rect.H), p.rect.W, p.rect.H)
		for y, c := range cells {
			c = padTo(c, p.rect.W)
			if p.pos == StripSide {
				rows[p.rect.Y+y] = c + rows[p.rect.Y+y]
			} else {
				rows[p.rect.Y+y] = c
			}
		}
	}
	return rows
}

// applyOverlays runs the registered overlays over the body rows.
func (m *Model) applyOverlays(rows []string, lay Layout) {
	list := overlay.snapshot()
	if len(list) == 0 {
		return
	}
	env := m.env()
	for _, e := range list {
		e.v(env, lay, rows)
	}
}

// hitRegion offers a mouse event to the registered regions when no dialog is
// open and reports whether one handled it.
func (m *Model) hitRegion(q *queue, lay Layout, ev dialogs.Mouse) bool {
	for _, e := range hits.snapshot() {
		if out, ok := e.v(m, m.env(), lay, ev); ok {
			m.push(q, out)
			return true
		}
	}
	return false
}

// insetMouse converts a body-relative mouse event to the coordinates of the
// route inside the strips. It reports false when the event is on a strip.
func (m *Model) insetMouse(lay Layout, ev *dialogs.Mouse) bool {
	placed, in := m.placeStrips(lay.Body.W, lay.Body.H)
	if len(placed) == 0 {
		return true
	}
	if ev.X < in.X || ev.X >= in.X+in.W || ev.Y < in.Y || ev.Y >= in.Y+in.H {
		return false
	}
	ev.X -= in.X
	ev.Y -= in.Y
	return true
}
