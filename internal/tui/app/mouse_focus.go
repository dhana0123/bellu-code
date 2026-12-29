package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Pane names a part of a route that can hold the keyboard focus (Requirement
// 21.92). The terminal panel is a dialog and keeps the Dialog focus.
type Pane string

// Panes of the Session_View.
const (
	PaneComposer Pane = "composer"
	PaneTimeline Pane = "timeline"
	PaneSidebar  Pane = "sidebar"
)

// PaneRect is the place of one pane in the route body (cells relative to the
// top-left cell of the route). Edge is the column of the pane's border, which
// the root draws with the primary token while the pane has the focus.
type PaneRect struct {
	Pane Pane
	Rect Rect
	Edge int
}

// PaneView is implemented by views that have panes. It returns the panes that
// a Render of the same size draws.
type PaneView interface {
	Panes(env Env, w, h int) []PaneRect
}

// mouseExt is the state of the mouse and focus extensions of the root: the
// wheel burst, the drag selection and the focused pane.
type mouseExt struct {
	wheelPrev time.Time
	wheelN    int

	sel selection

	focus    Pane
	focusSet bool // a click or a focus key chose the pane; before that none is marked
}

// screenPane is a pane in screen cells.
type screenPane struct {
	Pane Pane
	Rect Rect
	Edge int
}

// routeOrigin returns the screen cell of the top-left cell of the route area:
// below the body strips and the Session_Tab strip.
func (m *Model) routeOrigin(lay Layout) (x, y int) {
	_, in := m.placeStrips(lay.Body.W, lay.Body.H)
	x, y = lay.Body.X+in.X, lay.Body.Y+in.Y
	if m.tabStripShown() {
		y++
	}
	return x, y
}

// screenPanes returns the panes of the current route in screen cells.
func (m *Model) screenPanes(lay Layout) []screenPane {
	pv, ok := m.reg.view(m.st.Route).(PaneView)
	if !ok {
		return nil
	}
	_, in := m.placeStrips(lay.Body.W, lay.Body.H)
	ox, oy := m.routeOrigin(lay)
	h := in.H
	if m.tabStripShown() {
		h--
	}
	if in.W <= 0 || h <= 0 {
		return nil
	}
	var out []screenPane
	for _, p := range pv.Panes(m.env(), in.W, h) {
		r := p.Rect
		out = append(out, screenPane{p.Pane, Rect{r.X + ox, r.Y + oy, r.W, r.H}, p.Edge + ox})
	}
	return out
}

func (p screenPane) contains(x, y int) bool {
	return x >= p.Rect.X && x < p.Rect.X+p.Rect.W && y >= p.Rect.Y && y < p.Rect.Y+p.Rect.H
}

// paneAt returns the pane under a screen cell.
func (m *Model) paneAt(lay Layout, x, y int) (screenPane, bool) {
	for _, p := range m.screenPanes(lay) {
		if p.contains(x, y) {
			return p, true
		}
	}
	return screenPane{}, false
}

// Focus returns the pane that holds the keyboard focus.
func (m *Model) Focus() Pane {
	if m.mx.focus == "" {
		return PaneComposer
	}
	return m.mx.focus
}

func (m *Model) setFocus(p Pane) {
	m.mx.focus, m.mx.focusSet = p, true
}

func init() {
	// A click gives the pane under it the keyboard focus. The region never
	// consumes the click, so the view still sees it. It does not run while a
	// Dialog is open, which keeps the Dialog focus (Requirement 21.92).
	AddHitRegion("mouse_focus", -100, func(m *Model, _ Env, lay Layout, ev dialogs.Mouse) (Outcome, bool) {
		if ev.Wheel != 0 {
			return Outcome{}, false
		}
		if p, ok := m.paneAt(lay, ev.X, ev.Y); ok {
			m.setFocus(p.Pane)
		}
		return Outcome{}, false
	})
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActPaneFocusLeft:  func(m *Model, _ Env, _ keys.Action) Outcome { m.focusMove(-1); return Outcome{} },
		keys.ActPaneFocusRight: func(m *Model, _ Env, _ keys.Action) Outcome { m.focusMove(1); return Outcome{} },
	})
	RegisterMsgHandler("mouse_focus_keys", 30, focusKeys)
}

// focusMove moves the focus to the Session_View (dir < 0) or to the right pane
// (dir > 0): the sidebar when it is shown (Requirement 21.93).
func (m *Model) focusMove(dir int) {
	if dir < 0 {
		m.setFocus(PaneComposer)
		return
	}
	for _, p := range m.screenPanes(m.layout()) {
		if p.Pane == PaneSidebar {
			m.setFocus(PaneSidebar)
			return
		}
	}
}

// focusKeys keeps typing in the Composer and lets the arrow keys scroll the
// Timeline while it has the focus. Printable text moves the focus back to the
// Composer, where it is typed.
func focusKeys(m *Model, _ Env, msg any) (Outcome, bool) {
	kp, ok := msg.(tea.KeyPressMsg)
	if !ok || m.Focus() == PaneComposer || len(m.live) > 0 || m.mach.IsArmed() {
		return Outcome{}, false
	}
	k := toKey(kp)
	// Only the plain arrows scroll: ctrl+up, alt+down and the like keep their
	// own actions (the sidebar session keys, the tab keys).
	c := k.Chord
	plain := !c.Ctrl && !c.Alt && !c.Shift && !c.Super && k.Text == ""
	switch {
	case m.Focus() == PaneTimeline && c.Key == "up" && plain:
		return Outcome{Msgs: []any{RunAction{Action: keys.ActLineUp}}}, true
	case m.Focus() == PaneTimeline && c.Key == "down" && plain:
		return Outcome{Msgs: []any{RunAction{Action: keys.ActLineDown}}}, true
	case k.Text != "":
		m.mx.focus = PaneComposer
	}
	return Outcome{}, false
}

// ---- drawing ----

// primaryFG returns the foreground sequence of the `primary` token for the
// current mode, or "" when the theme cannot be read.
func (m *Model) primaryFG() string {
	return m.tokenSeq("primary", false)
}

// tokenSeq returns the SGR sequence that sets the foreground (or, with bg, the
// background) to a theme token of the current mode. NO_COLOR returns "".
func (m *Model) tokenSeq(tok theme.Token, bg bool) string {
	if m.getenv != nil && theme.NoColor(m.getenv) {
		return ""
	}
	th := theme.Or(m.st.Theme.Colors)
	if th == nil {
		return ""
	}
	mode := theme.Dark
	if m.st.Theme.Mode == string(theme.Light) {
		mode = theme.Light
	}
	c, err := th.Color(mode, tok)
	if err != nil {
		return ""
	}
	if bg {
		return render.BG(c.R, c.G, c.B)
	}
	return render.FG(c.R, c.G, c.B)
}

// paneOverlay marks the border of the focused pane with the `primary` token.
// Nothing is drawn before a click or a focus key chose a pane, nor while a
// Dialog holds the focus.
func (m *Model) paneOverlay(rows []string, lay Layout) {
	if !m.mx.focusSet || len(m.live) > 0 {
		return
	}
	fg := m.primaryFG()
	for _, p := range m.screenPanes(lay) {
		if p.Pane != m.Focus() {
			continue
		}
		col := p.Edge - lay.Body.X
		for y := p.Rect.Y; y < p.Rect.Y+p.Rect.H; y++ {
			if y < lay.Body.Y || y >= lay.Body.Y+len(rows) || col < 0 {
				continue
			}
			rows[y-lay.Body.Y] = render.ReplaceCell(rows[y-lay.Body.Y], col, func(cell string) string {
				if cell == " " {
					cell = "▎"
				}
				if fg == "" {
					return cell
				}
				return fg + cell + "\x1b[39m"
			})
		}
	}
}
