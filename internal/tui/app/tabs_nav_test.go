package app

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func newTabsShell(t *testing.T, pos string, gallery bool) *shellHarness {
	t.Helper()
	p := prefs.Default()
	// The strip tests read the numbers and every directory, as before the defaults changed.
	p.Ext = map[string]any{prefs.KeyTabsPosition: pos, prefs.KeyGallery: gallery,
		prefs.KeyTabsScope: prefs.TabsScopeAll, prefs.KeyTabsIndicators: prefs.TabsIndicatorNumbers}
	return newShell(t, Options{Prefs: p})
}

func idle(id string) store.SessionIdle {
	return store.SessionIdle{Data: wire.SessionIdleData{SessionID: id}}
}

func TestUnreadMarksNextPrevAndClear(t *testing.T) {
	s := newTabsShell(t, "top", false)
	s.openSessions("a", "b", "c")
	s.SendAll(idle("a"), store.SessionError{Data: wire.SessionErrorData{SessionID: "b"}})
	if k := s.State().TabNav; k.Kind("a") != store.UnreadActivity || k.Kind("b") != store.UnreadError {
		t.Fatalf("marks %v", k.Unread)
	}
	scr := screen(s.Headless, 100, 30)
	if !strings.Contains(scr, "●1 a") || !strings.Contains(scr, "!2 b") {
		t.Fatalf("marks not drawn:\n%s", scr)
	}
	s.SendAll(RunAction{keys.ActTabUnreadNext}) // from c wraps to a
	if s.State().Route.SessionID != "a" || s.State().TabNav.Kind("a") != store.UnreadNone {
		t.Fatalf("route %+v marks %v", s.State().Route, s.State().TabNav.Unread)
	}
	s.SendAll(RunAction{keys.ActTabUnreadNext}) // b
	s.SendAll(RunAction{keys.ActTabUnreadNext}) // none left
	if s.State().Route.SessionID != "b" || !strings.Contains(s.toasts(), "No unread tabs") {
		t.Fatalf("route %+v toasts %q", s.State().Route, s.toasts())
	}
	s.SendAll(idle("c"), RunAction{keys.ActTabUnreadPrev})
	if s.State().Route.SessionID != "c" {
		t.Fatalf("prev unread: %+v", s.State().Route)
	}
}

func TestTabHistoryBackForward(t *testing.T) {
	s := newTabsShell(t, "top", false)
	s.openSessions("a", "b", "c")
	s.SendAll(RunAction{keys.ActTabHistoryBack})
	if s.State().Route.SessionID != "b" {
		t.Fatalf("back: %+v", s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabHistoryBack})
	if got := s.State().TabNav.History; len(got) != 3 || s.State().Route.SessionID != "a" {
		t.Fatalf("history %v route %+v", got, s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabHistoryFwd})
	if s.State().Route.SessionID != "b" || len(s.State().TabNav.History) != 3 {
		t.Fatalf("forward: %+v %v", s.State().Route, s.State().TabNav.History)
	}
	s.SendAll(RunAction{keys.ActTabSlot1}) // another command: entries after b go, a joins
	if got := strings.Join(s.State().TabNav.History, ""); got != "aba" {
		t.Fatalf("history %q", got)
	}
	// A closed tab is skipped.
	s.SendAll(RunAction{keys.ActTabSlot3}, RunAction{keys.ActTabClose}) // closes c
	s.SendAll(RunAction{keys.ActTabHistoryBack})
	if r := s.State().Route; r.Kind != store.RouteSession || r.SessionID == "c" {
		t.Fatalf("back reached a closed tab: %+v", r)
	}
}

func TestTabStripPositions(t *testing.T) {
	for _, c := range []struct {
		pos  string
		want func(rows []string) bool
	}{
		{"top", func(r []string) bool { return strings.Contains(r[0], "▎ 3 c") }},
		{"horizontal", func(r []string) bool { return strings.Contains(r[0], "▎ 3 c") }},
		{"bottom", func(r []string) bool { return strings.Contains(r[0], "▎ 3 c") }}, // read as horizontal
		{"vertical", func(r []string) bool {
			return strings.HasPrefix(r[2], " 3 c") || strings.HasPrefix(r[2], ">3 c") || strings.HasPrefix(r[2], "> 3 c")
		}},
		{"side", func(r []string) bool { // read as vertical
			return strings.HasPrefix(r[2], " 3 c") || strings.HasPrefix(r[2], ">3 c") || strings.HasPrefix(r[2], "> 3 c")
		}},
	} {
		s := newTabsShell(t, c.pos, false)
		s.openSessions("a", "b", "c")
		rows := strings.Split(screen(s.Headless, 100, 30), "\n")
		if !c.want(rows) {
			t.Errorf("%s:\n%s", c.pos, strings.Join(rows, "\n"))
		}
		if c.pos == "side" || c.pos == "vertical" {
			if !strings.Contains(rows[0], "1 a") || !strings.Contains(rows[1], "2 b") {
				t.Errorf("rail rows:\n%s", strings.Join(rows[:4], "\n"))
			}
			if w := strings.Index(rows[0], "│"); w != SideRailWidth-1 {
				t.Errorf("rail border at %d, want %d", w, SideRailWidth-1)
			}
		}
	}
}

func TestUnknownPageShowsNotFound(t *testing.T) {
	saved := NotFoundScreen
	t.Cleanup(func() { NotFoundScreen = saved })
	NotFoundScreen = func(id string) View { return &recorder{} }
	s := newTabsShell(t, "top", false)
	s.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: "plugin.demo"}})
	if r := s.State().Route; r.Page != PageNotFoundPrefix+"plugin.demo" {
		t.Fatalf("route %+v", r)
	}
	s.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: PageSettings}})
	if r := s.State().Route; r.Page != PageSettings {
		t.Fatalf("a known page must stay: %+v", r)
	}
}

func TestGalleryNeedsPreferenceAndStatsNeedsSession(t *testing.T) {
	s := newTabsShell(t, "top", false)
	s.Send(RunAction{keys.ActRouteGallery})
	if s.State().Route.Kind == store.RoutePage || !strings.Contains(s.toasts(), "tui.gallery") {
		t.Fatalf("gallery opened with the preference off: %+v %q", s.State().Route, s.toasts())
	}
	s.Send(RunAction{keys.ActRouteStats})
	if s.State().Route.Kind == store.RoutePage {
		t.Fatal("stats opened outside a session")
	}
	g := newTabsShell(t, "top", true)
	g.Send(RunAction{keys.ActRouteGallery})
	if g.State().Route.Page != PageGallery {
		t.Fatalf("route %+v", g.State().Route)
	}
	if keys.Hidden(keys.ActRouteGallery) {
		t.Fatal("gallery action hidden while tui.gallery is true")
	}
	h := newTabsShell(t, "top", false)
	h.Send(idle("x"))
	if !keys.Hidden(keys.ActRouteGallery) {
		t.Fatal("gallery action listed while tui.gallery is false")
	}
	h.openSessions("a")
	h.Send(RunAction{keys.ActRouteStats})
	if h.State().Route.Page != PageStats {
		t.Fatalf("route %+v", h.State().Route)
	}
}

func TestPaletteListsTabCommandsWithKeys(t *testing.T) {
	res, _ := keys.Resolve(keys.Defaults(), nil)
	t.Cleanup(func() { keys.SetPaletteState(keys.PaletteState{TabsOn: true}) })
	keys.SetPaletteState(keys.PaletteState{TabsOn: true})
	got := map[keys.Action]string{}
	for _, it := range keys.Palette(res, "").Items {
		got[it.Action] = it.Key
	}
	for _, a := range []keys.Action{keys.ActTabUnreadNext, keys.ActTabUnreadPrev} {
		if k, ok := got[a]; !ok || k == "" {
			t.Errorf("%s: listed=%v key=%q", a, ok, k)
		}
	}
	// The tab history rows leave the palette (Requirement 4.9).
	for _, a := range []keys.Action{keys.ActTabHistoryBack, keys.ActTabHistoryFwd} {
		if _, ok := got[a]; ok {
			t.Errorf("%s still listed", a)
		}
	}
}
