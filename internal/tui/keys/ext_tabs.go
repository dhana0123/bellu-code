package keys

import "sync"

// Actions of the tab and route screen group (Requirements 21.1, 21.5, 21.8,
// 21.10, 21.12).
const (
	ActTabUnreadNext  Action = "tab.unread_next"
	ActTabUnreadPrev  Action = "tab.unread_prev"
	ActTabHistoryBack Action = "tab.history_back"
	ActTabHistoryFwd  Action = "tab.history_forward"
	ActRouteStats     Action = "route.stats"
	ActRouteGallery   Action = "route.gallery"
)

// Leader sequences use punctuation that no earlier default takes.
func init() {
	RegisterGroup("tabs", []ExtAction{
		{ID: ActTabUnreadNext, Title: "Next unread tab", Ctx: CtxGlobal, Key: "<leader>}"},
		{ID: ActTabUnreadPrev, Title: "Previous unread tab", Ctx: CtxGlobal, Key: "<leader>{"},
		{ID: ActTabHistoryBack, Title: "Tab history back", Ctx: CtxGlobal, Key: "<leader>("},
		{ID: ActTabHistoryFwd, Title: "Tab history forward", Ctx: CtxGlobal, Key: "<leader>)"},
		{ID: ActRouteStats, Title: "Session statistics", Ctx: CtxGlobal, Key: "<leader>$"},
		{ID: ActRouteGallery, Title: "Component gallery", Ctx: CtxGlobal, Key: "<leader>&"},
	})
}

// dynHidden lets the app hide actions by a preference (the Command_Palette has
// no access to the preferences). The Component gallery starts hidden, as
// tui.gallery is false by default (Requirement 21.5).
var dynHidden = struct {
	mu sync.RWMutex
	m  map[Action]bool
}{m: map[Action]bool{ActRouteGallery: true}}

// SetHidden hides or shows a with the Command_Palette.
func SetHidden(a Action, hidden bool) {
	dynHidden.mu.Lock()
	dynHidden.m[a] = hidden
	dynHidden.mu.Unlock()
}

func hiddenDyn(a Action) bool {
	dynHidden.mu.RLock()
	defer dynHidden.mu.RUnlock()
	return dynHidden.m[a]
}
