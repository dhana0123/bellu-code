package app

// FullBodyView is implemented by a view that fills the whole screen while it
// shows something full screen, such as the Diff_Viewer in full screen mode
// (Requirement 21.36). While FullBody is true the root draws no strip around
// the route (the Session_Tab strip and the registered strips) and no footer
// row, and the route gets every row of the screen.
type FullBodyView interface {
	FullBody(env Env) bool
}

// fullBody reports whether the view of the current route asks for the whole
// screen.
func (m *Model) fullBody() bool {
	fv, ok := m.reg.view(m.st.Route).(FullBodyView)
	return ok && fv.FullBody(m.env())
}

// layoutFor is the layout of the screen: ComputeLayout, or in full body mode
// the same with the footer row given to the body.
func (m *Model) layoutFor(w, h int) Layout {
	dialog, toasts := len(m.live) > 0, len(visibleToasts(m.st.Toasts))
	if h > 0 && m.fullBody() {
		lay := ComputeLayout(w, h+1, dialog, toasts) // the body gets h rows
		lay.Footer = Rect{}
		return lay
	}
	return ComputeLayout(w, h, dialog, toasts)
}
