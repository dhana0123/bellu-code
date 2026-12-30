package app

import (
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func tabState(ext map[string]any, dirs map[string]string) store.State {
	st := store.NewState()
	st.Prefs.Ext = ext
	st.Sessions = map[string]*store.SessionState{}
	for id, d := range dirs {
		st.Sessions[id] = &store.SessionState{Meta: wire.SessionInfo{ID: id, Title: id, Directory: d}}
	}
	return st
}

func TestTabsEnoughByMode(t *testing.T) {
	cases := []struct {
		mode string
		open int
		want bool
	}{
		{"auto", 0, false}, {"auto", 1, true}, {"auto", 2, true},
		{"on", 0, false}, {"on", 1, true}, {"on", 3, true},
		{"off", 1, false}, {"off", 5, false},
		{"", 2, true}, {"bogus", 1, true},
	}
	for _, c := range cases {
		p := prefs.Default()
		p.Ext = map[string]any{prefs.KeyTabsMode: c.mode}
		if got := tabsEnough(p, c.open); got != c.want {
			t.Errorf("mode %q open %d: %v, want %v", c.mode, c.open, got, c.want)
		}
	}
}

func TestTabsModeOnShowsOneTabAndOffHidesStrip(t *testing.T) {
	st := tabState(map[string]any{prefs.KeyTabsMode: "on"}, nil)
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "a"}
	st.TabNav = st.TabNav.WithTabs([]string{"a"}, 0)
	if !tabsHere(st) {
		t.Fatal("mode on must show the strip for one tab")
	}
	st.Prefs.Ext = map[string]any{prefs.KeyTabsMode: "off"}
	st.TabNav = st.TabNav.WithTabs([]string{"a", "b"}, 0)
	if tabsHere(st) {
		t.Fatal("mode off must never show the strip")
	}
}

func TestDirectoryScopeListsOnlyTheActiveDirectory(t *testing.T) {
	st := tabState(map[string]any{prefs.KeyTabsScope: "directory", prefs.KeyTabsIndicators: "numbers"},
		map[string]string{"a": "/x", "b": "/y", "c": "/x", "d": "/y"})
	tabs := Tabs{Items: []string{"a", "b", "c", "d"}, Active: 2}
	got := scopedTabs(tabs, st)
	if strings.Join(got.Items, "") != "ac" || got.Active != 1 {
		t.Fatalf("scoped %v active %d", got.Items, got.Active)
	}
	strip := TabStrip(tabs, st, 80)
	if strings.Contains(plainTabs(strip), "b") || strings.Contains(plainTabs(strip), "d") || !strings.Contains(plainTabs(strip), "▎ 2 c") {
		t.Fatalf("strip %q", strip)
	}
	m := &Model{st: st, tabs: tabs}
	if id, ok := m.scopedSlot(2); !ok || id != "c" {
		t.Fatalf("slot 2 = %q %v", id, ok)
	}
	if _, ok := m.scopedSlot(3); ok {
		t.Fatal("slot 3 must not exist among the shown tabs")
	}
	// Scope all lists every tab.
	st.Prefs.Ext = map[string]any{prefs.KeyTabsScope: "all"}
	if got := scopedTabs(tabs, st); len(got.Items) != 4 {
		t.Fatalf("scope all: %v", got.Items)
	}
}

func TestStatusIndicatorsReplaceNumbers(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	st := tabState(map[string]any{prefs.KeyTabsIndicators: "status"}, map[string]string{"a": "", "b": "", "c": "", "d": ""})
	st.Sessions["a"].Status = store.AgentBusy
	st.TabNav = st.TabNav.WithTabs([]string{"a", "b", "c", "d"}, 3)
	st.TabNav.Unread = map[string]store.UnreadKind{"b": store.UnreadError, "c": store.UnreadActivity}
	if g := tabGlyph(st, "b"); g != "!" {
		t.Errorf("error glyph %q", g)
	}
	if g := tabGlyph(st, "c"); g != "•" {
		t.Errorf("activity glyph %q", g)
	}
	if g := tabGlyph(st, "d"); g != "○" {
		t.Errorf("idle glyph %q", g)
	}
	if g := tabGlyph(st, "a"); !strings.Contains(strings.Join(render.SpinnerFrames, ""), g) {
		t.Errorf("busy glyph %q is no spinner frame", g)
	}
	strip := TabStrip(Tabs{Items: []string{"a", "b", "c", "d"}, Active: 3}, st, 120)
	for _, n := range []string{"1 ", "2 ", "3 ", "4 "} {
		if strings.Contains(plainTabs(strip), n+"a") || strings.Contains(plainTabs(strip), n+"b") {
			t.Errorf("number %q still in %q", n, strip)
		}
	}
	if !strings.Contains(plainTabs(strip), "! b") || !strings.Contains(plainTabs(strip), "• c") || !strings.Contains(plainTabs(strip), "▎ ○ d") {
		t.Fatalf("strip %q", strip)
	}
	// The number keys still select the tabs.
	m := &Model{st: st, tabs: Tabs{Items: []string{"a", "b", "c", "d"}, Active: 3}}
	if id, ok := m.scopedSlot(2); !ok || id != "b" {
		t.Fatalf("slot 2 = %q", id)
	}
	// numbers keeps the numbered strip.
	st.Prefs.Ext = map[string]any{prefs.KeyTabsIndicators: "numbers"}
	if s := TabStrip(Tabs{Items: []string{"a", "b"}, Active: 0}, st, 80); !strings.Contains(plainTabs(s), "▎ 1 a") || !strings.Contains(plainTabs(s), "2 b") {
		t.Fatalf("default strip %q", s)
	}
}

func TestTabSettingsDefaults(t *testing.T) {
	p := prefs.Default()
	if tabsMode(p) != "auto" || !tabsDirectoryScope(p) || !tabsStatus(p) || tabsPosition(p) != prefs.TabsHorizontal {
		t.Fatal("defaults must be auto, directory, status, horizontal")
	}
}

var tabSGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// plainTabs is the strip without its color codes.
func plainTabs(s string) string { return tabSGR.ReplaceAllString(s, "") }
