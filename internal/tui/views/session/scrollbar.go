package session

import (
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The session part of task 23.6 (Requirements 22.1 to 22.10): the Scrollbar
// column with click and drag, scroll on send, the expand and fold actions of
// the Activity_Summary and the compaction row, and the move to a new
// Verbosity_Level. It plugs in through the body decorator, the child renderer
// of the timeline, and the registries of the root.

// scrollbarCols is the width the Scrollbar reserves: one blank column and the
// bar (Requirement 22.4).
const scrollbarCols = 2

// scrollGeom is where the Scrollbar was drawn in the last frame, in cells of
// the route area, for the mouse.
type scrollGeom struct {
	id       string
	col, top int // column of the bar and first row of the Timeline
	rows     int // track height
	total    int // content height
	pos      int // first row of the thumb
	size     int // thumb length
}

// viewExt is what task 23.6 keeps per View.
type viewExt struct {
	level    map[string]string // verbosity applied to the expand state, by session
	lastUser map[string]string // newest user message seen, by session
	geo      scrollGeom
	drag     struct {
		on   bool
		grab int // row of the thumb the pointer holds
	}
}

var vx = struct {
	mu sync.Mutex
	m  map[*View]*viewExt
}{m: map[*View]*viewExt{}}

// lastView is the View that drew last. The handlers the root runs have no
// access to the view, so they reach it here.
var lastView atomic.Pointer[View]

func extOf(v *View) *viewExt {
	vx.mu.Lock()
	defer vx.mu.Unlock()
	x := vx.m[v]
	if x == nil {
		x = &viewExt{level: map[string]string{}, lastUser: map[string]string{}}
		vx.m[v] = x
	}
	return x
}

func init() {
	RegisterBodyDecorator(viewDecorator)
	timeline.SetChildRenderer(childRows)
	app.RegisterHandlers(map[keys.Action]app.Handler{
		keys.ActToggleCompaction: func(m *app.Model, env app.Env, _ keys.Action) app.Outcome {
			return withView(m, env, func(v *View, id string, s *sessState) app.Outcome { return v.toggleCompaction(env, id, s) })
		},
		keys.ActToggleActivity: func(m *app.Model, env app.Env, _ keys.Action) app.Outcome {
			return withView(m, env, func(v *View, id string, s *sessState) app.Outcome { return v.toggleActivity(env, id, s) })
		},
	})
	app.RegisterMsgHandler("view22_scrollbar", 10, scrollbarMouse)
	app.AddHitRegion("view22_rows", 10, rowClick)
}

// withView runs fn for the View that draws the route of the session.
func withView(m *app.Model, env app.Env, fn func(*View, string, *sessState) app.Outcome) app.Outcome {
	v := lastView.Load()
	if v == nil || env.State.Route.Kind != store.RouteSession {
		return app.Outcome{}
	}
	id := routeID(env)
	return fn(v, id, v.sess(id))
}

// viewDecorator keeps the per-frame state of task 23.6 and reserves the
// Scrollbar columns. It runs for every frame of the Session_View, so the work
// it does is idempotent: it acts only when a value changed.
func viewDecorator(v *View, env app.Env, id string, w, h int) *BodyColumns {
	lastView.Store(v)
	x := extOf(v)
	s := v.sess(id)
	v.syncVerbosity(env, id, s, x)
	v.syncFolds(id, s)
	v.syncSubmitScroll(env, id, s, x)
	x.geo = scrollGeom{}
	if !env.State.Prefs.Bool(prefs.KeyScrollbar) || h < 1 || w <= scrollbarCols {
		return nil
	}
	// The first frame of a session has no layout yet, and content that was
	// added since the last frame is not in it: measure the layout this frame
	// draws before deciding whether the bar is needed (Requirement 22.5).
	if s.layout == nil || s.layout.Total() <= h {
		v.prepareLayout(env, id, w, h)
	}
	if s.layout.Total() <= h {
		return nil // the content fits: no column and no bar (Requirement 22.5)
	}
	prof := v.profile(env)
	return &BodyColumns{Right: scrollbarCols, Paint: func(rows int) []string {
		total := s.layout.Total()
		pos, size := render.ScrollThumb(total, rows, s.layout.Offset(s.scroll, rows), rows)
		cells := render.ScrollbarCells(prof, rows, pos, size)
		out := make([]string, rows)
		for i := range out {
			out[i] = " " + cells[i]
		}
		if size > 0 {
			x.geo = scrollGeom{id: id, col: v.mainX + s.tlX + w - 1, top: s.tlY, rows: rows, total: total, pos: pos, size: size}
		}
		return out
	}}
}

// syncVerbosity applies the expand state of a Verbosity_Level when the level
// of the session changes: high expands every group and compaction, the other
// levels return to the collapsed defaults (Requirement 22.8).
func (v *View) syncVerbosity(env app.Env, id string, s *sessState, x *viewExt) {
	level := timeline.NormalizeVerbosity(env.State.Prefs.String(prefs.KeyVerbosity))
	prev, known := x.level[id]
	if known && prev == level {
		return
	}
	x.level[id] = level
	if !known && level != timeline.VerbosityHigh {
		return
	}
	s.expand = timeline.ExpandForVerbosity(s.expand, level, s.rows)
	if level == timeline.VerbosityHigh {
		timeline.SetFolds(id, nil)
	}
}

// syncFolds unfolds a compaction summary that the Find_Bar matches (22.10).
func (v *View) syncFolds(id string, s *sessState) {
	if !s.find.Open || s.find.Query == "" {
		return
	}
	f := timeline.FoldsOf(id)
	if next := timeline.UnfoldMatching(f, s.rows, s.find.Query); len(next) != len(f) {
		timeline.SetFolds(id, next)
	}
}

// syncSubmitScroll scrolls to the newest row when a prompt was sent and
// `tui.submit_scroll` is `bottom`, and resumes following the bottom (22.2).
// A user message that appears in a loaded session is a sent prompt. With
// `keep` the scroll position stays.
func (v *View) syncSubmitScroll(env app.Env, id string, s *sessState, x *viewExt) {
	ss := env.State.Sessions[id]
	if ss == nil || ss.Loading != store.LoadLoaded {
		return
	}
	last := ""
	for _, m := range ss.OrderedMessages() {
		if m.Meta.Role == "user" {
			last = m.Meta.ID
		}
	}
	prev, known := x.lastUser[id]
	x.lastUser[id] = last
	if !known || last == "" || last == prev {
		return
	}
	if env.State.Prefs.String(prefs.KeySubmitScroll) == prefs.SubmitScrollKeep {
		return
	}
	s.scroll = store.ScrollState{Pinned: true}
}

// visibleRows returns the first and last row index in view.
func (s *sessState) visibleRows() (first, last int) {
	if s.layout == nil || len(s.rows) == 0 {
		return 0, -1
	}
	vp := max(s.viewport, 1)
	off := s.layout.Offset(s.scroll, vp)
	first, _ = s.layout.RowAt(off)
	last, ok := s.layout.RowAt(off + vp - 1)
	if !ok {
		last = len(s.rows) - 1
	}
	return first, min(last, len(s.rows)-1)
}

// toggleCompaction folds or unfolds the lowest compaction summary in view.
func (v *View) toggleCompaction(env app.Env, id string, s *sessState) app.Outcome {
	first, last := s.visibleRows()
	i, ok := timeline.LowestFoldable(s.rows, first, last)
	if !ok {
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, "No compaction summary to fold", env)}}
	}
	timeline.SetFolds(id, timeline.ToggleFold(timeline.FoldsOf(id), s.rows[i]))
	return app.Outcome{}
}

// toggleActivity expands or collapses the Activity_Summary of the selected
// message, or the last one in view (22.7).
func (v *View) toggleActivity(env app.Env, id string, s *sessState) app.Outcome {
	idx := -1
	if ss := env.State.Sessions[id]; ss != nil && s.selected >= 0 {
		if ms := ss.OrderedMessages(); s.selected < len(ms) {
			for i, r := range s.rows {
				if r.Kind == timeline.RowActivity && r.MessageID == ms[s.selected].Meta.ID {
					idx = i
				}
			}
		}
	}
	if idx < 0 {
		first, last := s.visibleRows()
		for i := min(last, len(s.rows)-1); i >= max(first, 0); i-- {
			if s.rows[i].Kind == timeline.RowActivity {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, "No activity summary to expand", env)}}
	}
	s.expand = timeline.ToggleRow(s.expand, s.rows[idx])
	return app.Outcome{}
}

// rowClick toggles an Activity_Summary or a foldable compaction row that the
// user clicks. Other clicks go on to the view.
func rowClick(m *app.Model, env app.Env, _ app.Layout, ev dialogs.Mouse) (app.Outcome, bool) {
	v := lastView.Load()
	if v == nil || ev.Wheel != 0 || env.State.Route.Kind != store.RouteSession {
		return app.Outcome{}, false
	}
	ox, oy := m.RouteOrigin()
	id := routeID(env)
	s := v.sess(id)
	x, y := ev.X-ox-v.mainX-s.tlX, ev.Y-oy-s.tlY
	if s.layout == nil || s.tlH <= 0 || x < 0 || x >= s.viewW || y < 0 || y >= s.tlH {
		return app.Outcome{}, false
	}
	i, ok := s.layout.RowAt(s.layout.Offset(s.scroll, max(s.viewport, 1)) + y)
	if !ok || i >= len(s.rows) {
		return app.Outcome{}, false
	}
	row := s.rows[i]
	if row.Kind == timeline.RowTool && len(row.Parts) > 0 {
		if _, isShell := shellDialog(row.Parts[0]); isShell {
			return app.Outcome{}, false // a shell row opens its output dialog
		}
	}
	switch {
	case row.Kind == timeline.RowActivity, row.Kind == timeline.RowReasoning,
		row.Kind == timeline.RowToolGroup, row.Kind == timeline.RowTool:
		// As on the Web_App a click opens or closes Thinking, an Explored
		// group or a tool card, in place.
		if ev.Release {
			return app.Outcome{}, true
		}
		s.expand = timeline.ToggleRow(s.expand, row)
	case timeline.Foldable(row):
		timeline.SetFolds(id, timeline.ToggleFold(timeline.FoldsOf(id), row))
	case row.Kind == timeline.RowUser && userLong(row.Text, s.viewW):
		// A long user message shows its first lines; a click shows it all.
		s.expand = timeline.ToggleRow(s.expand, row)
	default:
		return app.Outcome{}, false
	}
	return app.Outcome{}, true
}

// scrollbarMouse handles the Scrollbar: a click on the track scrolls one page
// toward it, a press on the thumb starts a drag that scrolls in proportion,
// motion moves it and the release ends it (Requirement 22.5).
func scrollbarMouse(m *app.Model, env app.Env, msg any) (app.Outcome, bool) {
	v := lastView.Load()
	if v == nil || !m.MouseWanted() || env.State.Route.Kind != store.RouteSession {
		return app.Outcome{}, false
	}
	x := extOf(v)
	switch e := msg.(type) {
	case tea.MouseClickMsg:
		mm := tea.Mouse(e)
		if mm.Button != tea.MouseLeft {
			return app.Outcome{}, false
		}
		ox, oy := m.RouteOrigin()
		g := x.geo
		r := mm.Y - oy - g.top
		if g.size == 0 || g.id != routeID(env) || mm.X-ox != g.col || r < 0 || r >= g.rows {
			return app.Outcome{}, false
		}
		s := v.sess(g.id)
		if s.layout == nil {
			return app.Outcome{}, false
		}
		switch {
		case r >= g.pos && r < g.pos+g.size:
			x.drag.on, x.drag.grab = true, r-g.pos
		case r < g.pos:
			s.scroll = timeline.Scroll(s.layout, s.scroll, max(s.viewport, 1), timeline.PageUp)
		default:
			s.scroll = timeline.Scroll(s.layout, s.scroll, max(s.viewport, 1), timeline.PageDown)
		}
		return app.Outcome{}, true
	case tea.MouseMotionMsg:
		mm := tea.Mouse(e)
		if !x.drag.on || mm.Button != tea.MouseLeft {
			return app.Outcome{}, false
		}
		g := x.geo
		s := v.sess(routeID(env))
		if g.size == 0 || s.layout == nil {
			x.drag.on = false
			return app.Outcome{}, false
		}
		_, oy := m.RouteOrigin()
		pos := mm.Y - oy - g.top - x.drag.grab
		vp := max(s.viewport, 1)
		s.scroll = s.layout.StateAt(render.ScrollOffset(g.total, vp, g.rows, pos), vp, s.scroll)
		return app.Outcome{}, true
	case tea.MouseReleaseMsg:
		if !x.drag.on {
			return app.Outcome{}, false
		}
		x.drag.on = false
		return app.Outcome{}, true
	}
	return app.Outcome{}, false
}

// childRows draws a row that an Activity_Summary stands for.
func childRows(row timeline.Row, ctx timeline.RowRenderCtx) []string {
	w := max(ctx.Width, 1)
	switch row.Kind {
	case timeline.RowTool, timeline.RowToolGroup:
		return tools.RenderRow(row, tools.RenderCtx{Width: w, Profile: ctx.Profile, Expanded: ctx.Expanded})
	case timeline.RowReasoning:
		return reasoningLines(row.Text, w, ctx.Expanded, false, ctx.Profile)
	case timeline.RowError:
		return clip([]string{"✗ " + row.Text}, w)
	case timeline.RowStatus:
		text := row.Text
		if text == "" {
			text = row.TypeName
		}
		return clip([]string{"• " + text}, w)
	}
	return nil
}
