package app

import (
	"slices"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Tab_History (Requirements 21.9 and 21.10). navigate calls tabActivated for
// every Session_Tab that becomes active: it clears the tab's Unread_Mark,
// records the tab in the history and refreshes the copy of the open tabs that
// the layout slots draw from. The history commands move the position first, so
// the record that follows finds its tab as the current entry and appends
// nothing.
func (m *Model) tabActivated(id string) {
	m.st.TabNav = m.st.TabNav.Clear(id).Record(id).WithTabs(m.tabs.Items, m.tabs.Active)
}

// historyStep runs the back (dir < 0) or forward (dir > 0) command.
func historyStep(m *Model, env Env, dir int) Outcome {
	open := func(id string) bool { return slices.Contains(m.tabs.Items, id) }
	cur := ""
	if m.st.Route.Kind == store.RouteSession {
		cur = m.st.Route.SessionID
	}
	step := m.st.TabNav.Forward
	none := "No later tab in the history"
	if dir < 0 {
		step, none = m.st.TabNav.Back, "No earlier tab in the history"
	}
	nav, id, ok := step(open, cur)
	if !ok {
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: none, At: env.Now.UnixMilli()}}}
	}
	m.st.TabNav = nav
	return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}}}}
}
