package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

var _ app.PaneView = (*View)(nil)

// Panes implements app.PaneView: the sidebar, the Timeline and the Composer of
// a w x h Render, for the pane focus (Requirement 21.92). It repeats the row
// arithmetic of Render and renderMain; a test keeps the two in step.
func (v *View) Panes(env app.Env, w, h int) []app.PaneRect {
	id := routeID(env)
	if w <= 0 || h <= 0 || v.permFull {
		return nil
	}
	sbW := 0
	switch {
	case v.sidebarDocked(w):
		sbW = SidebarWidth(env, w)
	case v.overlay:
		sbW = min(SidebarWidth(env, w)+4, w-1)
	}
	mw, mx := w, 0
	if sbW > 0 {
		mw, mx = max(w-sbW-1, 1), sbW+1
	}
	var out []app.PaneRect
	if sbW > 0 {
		out = append(out, app.PaneRect{Pane: app.PaneSidebar, Rect: app.Rect{X: 0, Y: 0, W: sbW, H: h}, Edge: sbW})
	}

	top := 1 // header
	if v.updateBanner(env, mw) != "" {
		top++
	}
	dock := v.promptDock(env, id, mw)
	bottom := len(dock)
	if v.hintLine(env, id, mw) != "" {
		bottom++
	}
	if s := v.per[id]; s != nil && s.find.Open {
		bottom++
	}
	bottom += len(v.extraComposerRows(env, id, mw))
	comp := len(v.composerLines(env, id, mw))
	bottom += comp
	below := 2 // status strip and footer hints
	if composerui.Footer(env.State, id, mw, composerui.NewPainter(v.profile(env))) != "" {
		below++
	}
	bottom += below
	th := h - top - bottom
	for th < 1 && len(dock) > 0 && bottom > 3 {
		bottom-- // small terminals drop dock lines first, as renderMain does
		th = h - top - bottom
	}
	if th > 0 {
		right, _ := v.bodyColumns(env, id, mw, th)
		out = append(out, app.PaneRect{Pane: app.PaneTimeline, Rect: app.Rect{X: mx, Y: top, W: mw - right, H: th}, Edge: mx})
	}
	// The Composer sits above the footer lines.
	if y := h - below - comp; comp > 0 && y >= top {
		out = append(out, app.PaneRect{Pane: app.PaneComposer, Rect: app.Rect{X: mx, Y: y, W: mw, H: comp}, Edge: mx})
	}
	return out
}
