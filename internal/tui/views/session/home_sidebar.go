package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The sidebar also shows beside the Home view (the new session page), docked
// on the left like in a session and hidden or shown with the same key. It is
// the same sidebar: navigation, projects and sessions, the key hints and the
// footer; the session-only sections are empty there.

var _ app.HomeSidebar = (*View)(nil)

// HomeSidebarWidth implements app.HomeSidebar.
func (v *View) HomeSidebarWidth(env app.Env, w int) int {
	if w < SidebarMinCols || v.files.SidebarHidden() {
		return 0
	}
	return SidebarWidth(env, w) + 1
}

// HomeSidebarRender implements app.HomeSidebar.
func (v *View) HomeSidebarRender(env app.Env, w, h int) []string {
	sb := v.renderSidebar(env, "", w-1, h)
	edge := sidebarEdge(env)
	out := make([]string, h)
	for i := range out {
		l := ""
		if i < len(sb) {
			l = sb[i]
		}
		out[i] = padRight(l, w-1) + edge
	}
	return out
}

// HomeSidebarMouse implements app.HomeSidebar: the ✕ hides the sidebar, a
// click runs a navigation row or a Projects row, the wheel scrolls it.
func (v *View) HomeSidebarMouse(env app.Env, m dialogs.Mouse) app.Outcome {
	if m.Wheel != 0 {
		rows := max(env.State.Prefs.ScrollSpeed, 1) * m.Wheel
		if m.Rows > 0 {
			rows = m.Rows * m.Wheel
		}
		v.sidebarWheel(m.X, rows)
		return app.Outcome{}
	}
	if m.Release {
		return app.Outcome{}
	}
	w := v.HomeSidebarWidth(env, env.State.Size.Width)
	if m.Y == 0 && v.sbScroll == 0 && m.X >= w-5 && m.X <= w-3 {
		return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActSidebar}}}
	}
	if out, ok := v.navClick(m.X, m.Y); ok {
		return out
	}
	if out, ok := sidebarProjectsClick(env, m.X, m.Y); ok {
		return out
	}
	if out, ok := sidebarMCPClick(m.X, m.Y); ok {
		return out
	}
	return app.Outcome{}
}

// HomeSidebarToggle implements app.HomeSidebar.
func (v *View) HomeSidebarToggle(app.Env) {
	v.files.SetSidebarHidden(!v.files.SidebarHidden())
}
