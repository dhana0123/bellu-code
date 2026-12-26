package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// The Pane_Handle of the docked sidebar (Requirements 22.46 to 22.50). The
// root reads the mouse and keeps the width (app.mouse_resize); this file gives
// the width and the edge cell to the Session_View through the hooks of
// body_registry.go.

// handleGlyph is the Pane_Handle: a heavy vertical bar.
const handleGlyph = "┃"

func init() {
	RegisterSidebarWidth(func(_ app.Env, total int) int { return app.SidebarWidthFor(total) })
	RegisterSidebarEdge(sidebarHandle)
	// The decorator runs in every frame of the Session_View and hands the state
	// store to the root, which reads layout.json from it.
	RegisterBodyDecorator(func(v *View, _ app.Env, _ string, _, _ int) *BodyColumns {
		app.SetLayoutStore(v.files)
		return nil
	})
}

// sidebarHandle draws the edge cell between the sidebar and the main column: `┃`
// in `border-weak-base`, and in `primary` while the pointer is over it or a drag
// is under way.
func sidebarHandle(env app.Env) string {
	var tok theme.Token = "border-weak-base"
	if app.SidebarHandleActive() {
		tok = "primary"
	}
	return screens.PainterWith(env.State.Theme.Mode, env.State.Theme.Colors).Paint(tok, handleGlyph)
}
