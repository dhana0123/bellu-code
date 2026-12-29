package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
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
	sbW := v.sidebarWidthFor(env, id, w)
	mw, mx := w, 0
	if sbW > 0 {
		mw, mx = max(w-sbW-1, 1), sbW+1
	}
	var out []app.PaneRect
	if sbW > 0 {
		out = append(out, app.PaneRect{Pane: app.PaneSidebar, Rect: app.Rect{X: 0, Y: 0, W: sbW, H: h}, Edge: sbW})
	}

	pad := columnPad(mw)
	cw := max(mw-2*pad, 1)
	bottom := 0
	if h >= 16 {
		bottom++ // the blank row above the prompt area
	}
	dock := v.promptDock(env, id, cw)
	bottom += len(dock)
	if v.hintLine(env, id, cw) != "" {
		bottom++
	}
	if s := v.per[id]; s != nil && s.find.Open {
		bottom++
	}
	bottom += len(v.extraComposerRows(env, id, cw))
	comp := len(v.composerLines(env, id, cw))
	bottom += comp
	below := 0 // the Prompt_Footer under the prompt block
	if v.promptFooter(env, id, cw) != "" {
		below++
	}
	bottom += below
	rowBelow := 0 // loading text or jump control under the Timeline
	if h-bottom >= 3 {
		rowBelow = 1
	}
	bottom += rowBelow
	top := 0
	if h >= 12 && env.State.Prefs.Bool(prefs.KeySessionHeader) {
		top = len(v.headerLines(env, id, cw))
	}
	th := h - top - bottom
	for th < 1 && len(dock) > 0 && bottom > 3 {
		bottom-- // small terminals drop dock lines first, as renderMain does
		th = h - top - bottom
	}
	if th > 0 {
		right, _ := v.bodyColumns(env, id, cw, th)
		out = append(out, app.PaneRect{Pane: app.PaneTimeline, Rect: app.Rect{X: mx + pad, Y: top, W: cw - right, H: th}, Edge: mx})
	}
	// The prompt block sits above the footer line.
	if y := h - below - comp; comp > 0 && y >= top {
		out = append(out, app.PaneRect{Pane: app.PaneComposer, Rect: app.Rect{X: mx, Y: y, W: mw, H: comp}, Edge: mx})
	}
	return out
}
