package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Route_Screen ids of Requirements 21.1 to 21.5 (the views are in views/routes).
const (
	PageStats   = "stats"
	PageDiff    = "diff"
	PageGallery = "gallery"
	// PageNotFoundPrefix starts the id of a not found screen; the rest is the
	// identifier that was asked for.
	PageNotFoundPrefix = "notfound:"
)

// NotFoundScreen builds the Route_Screen for an identifier the TUI does not
// provide (Requirement 21.4). views/routes sets it; while it is nil, unknown
// pages keep their placeholder.
var NotFoundScreen func(id string) View

func navigateTo(r store.Route) Outcome { return Outcome{Msgs: []any{store.Navigate{Route: r}}} }

func infoToast(env Env, text string) Outcome {
	return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: text, At: env.Now.UnixMilli()}}}
}

func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActTabUnreadNext:  func(m *Model, env Env, _ keys.Action) Outcome { return unreadStep(m, env, 1) },
		keys.ActTabUnreadPrev:  func(m *Model, env Env, _ keys.Action) Outcome { return unreadStep(m, env, -1) },
		keys.ActTabHistoryBack: func(m *Model, env Env, _ keys.Action) Outcome { return historyStep(m, env, -1) },
		keys.ActTabHistoryFwd:  func(m *Model, env Env, _ keys.Action) Outcome { return historyStep(m, env, 1) },
		keys.ActRouteStats: func(_ *Model, env Env, _ keys.Action) Outcome {
			if env.State.Route.Kind != store.RouteSession {
				return infoToast(env, "Open a session to see its statistics.")
			}
			return navigateTo(store.Route{Kind: store.RoutePage, Page: PageStats})
		},
		keys.ActRouteGallery: func(_ *Model, env Env, _ keys.Action) Outcome {
			if !env.State.Prefs.Bool(prefs.KeyGallery) {
				return infoToast(env, "The component gallery is off. Set tui.gallery to true.")
			}
			return navigateTo(store.Route{Kind: store.RoutePage, Page: PageGallery})
		},
	})
	RegisterMsgHandler("tabs.sync", 0, func(m *Model, _ Env, _ any) (Outcome, bool) {
		syncGalleryHidden(m)
		syncPaletteState(m)
		m.st.TabNav = m.st.TabNav.WithTabs(m.tabs.Items, m.tabs.Active)
		return Outcome{}, false
	})
	RegisterMsgHandler("tabs.notfound", 1, notFoundNavigate)
}

// knownPage reports whether the TUI provides page id.
func (m *Model) knownPage(id string) bool {
	if m.reg.HasPage(id) || strings.HasPrefix(id, PageNotFoundPrefix) {
		return true
	}
	for _, d := range Destinations {
		if d.ID == id {
			return true
		}
	}
	return false
}

// notFoundNavigate turns a Navigate to a page the TUI does not provide into a
// Navigate to a not found screen for that identifier (Requirement 21.4).
func notFoundNavigate(m *Model, _ Env, msg any) (Outcome, bool) {
	nav, ok := msg.(store.Navigate)
	if !ok || nav.Route.Kind != store.RoutePage || NotFoundScreen == nil || m.knownPage(nav.Route.Page) {
		return Outcome{}, false
	}
	id := PageNotFoundPrefix + nav.Route.Page
	m.reg.Page(id, NotFoundScreen(nav.Route.Page))
	return navigateTo(store.Route{Kind: store.RoutePage, Page: id}), true
}
