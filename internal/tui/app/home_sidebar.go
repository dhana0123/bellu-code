package app

import (
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// HomeSidebar draws the session sidebar beside the Home view, so the
// navigation and the projects stay on screen on the new session page. The
// Session_View provides it.
type HomeSidebar interface {
	// HomeSidebarWidth is the width the sidebar takes of a route area w cells
	// wide, its edge included; 0 when it is hidden or there is no room.
	HomeSidebarWidth(env Env, w int) int
	// HomeSidebarRender draws the sidebar in w cells (the edge included).
	HomeSidebarRender(env Env, w, h int) []string
	// HomeSidebarMouse handles a mouse event in the sidebar, in its cells.
	HomeSidebarMouse(env Env, ev dialogs.Mouse) Outcome
	// HomeSidebarToggle shows or hides the sidebar.
	HomeSidebarToggle(env Env)
}

var homeSide struct {
	mu sync.Mutex
	s  HomeSidebar
}

// SetHomeSidebar installs the sidebar of the Home view; nil removes it.
func SetHomeSidebar(s HomeSidebar) {
	homeSide.mu.Lock()
	homeSide.s = s
	homeSide.mu.Unlock()
}

func homeSidebar() HomeSidebar {
	homeSide.mu.Lock()
	defer homeSide.mu.Unlock()
	return homeSide.s
}

// homeSidebarW is the width of the Home sidebar of the current frame.
func (m *Model) homeSidebarW(w int) int {
	if m.st.Route.Kind != store.RouteHome {
		return 0
	}
	s := homeSidebar()
	if s == nil {
		return 0
	}
	return s.HomeSidebarWidth(m.env(), w)
}

// withHomeSidebar draws the Home sidebar on the left of the view rows.
func (m *Model) withHomeSidebar(w, h int, view func(w, h int) []string) []string {
	sw := m.homeSidebarW(w)
	if sw <= 0 || sw >= w {
		return view(w, h)
	}
	side := normalize(homeSidebar().HomeSidebarRender(m.env(), sw, h), sw, h)
	main := normalize(view(w-sw, h), w-sw, h)
	out := make([]string, h)
	for i := range out {
		out[i] = side[i] + main[i]
	}
	return out
}
