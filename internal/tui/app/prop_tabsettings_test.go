package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Feature: bellu-code-tui, Property 96: Tab visibility follows mode, scope and count
// **Validates: Requirements 22.70, 22.71, 22.72**
func TestPropTabVisibilityFollowsModeScopeAndCount(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		pool := []string{"a", "b", "c", "d", "e", "f"}
		n := rapid.IntRange(0, len(pool)).Draw(t, "tabs")
		items := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), n, n, func(s string) string { return s }).Draw(t, "items")
		active := -1
		if n > 0 {
			active = rapid.IntRange(0, n-1).Draw(t, "active")
		}
		mode := rapid.SampledFrom([]string{prefs.TabsModeAuto, prefs.TabsModeOn, prefs.TabsModeOff}).Draw(t, "mode")
		scope := rapid.SampledFrom([]string{prefs.TabsScopeAll, prefs.TabsScopeDirectory}).Draw(t, "scope")
		indicators := rapid.SampledFrom([]string{prefs.TabsIndicatorNumbers, prefs.TabsIndicatorStatus}).Draw(t, "indicators")

		st := store.NewState()
		st.Prefs.Ext = map[string]any{prefs.KeyTabsMode: mode, prefs.KeyTabsScope: scope, prefs.KeyTabsIndicators: indicators}
		st.Route = store.Route{Kind: store.RouteSession}
		if active >= 0 {
			st.Route.SessionID = items[active]
		}
		st.Sessions = map[string]*store.SessionState{}
		dirOf := map[string]string{}
		busy := map[string]bool{}
		mark := map[string]store.UnreadKind{}
		for _, id := range pool {
			dirOf[id] = rapid.SampledFrom([]string{"/x", "/y", "/z"}).Draw(t, "dir")
			ss := &store.SessionState{Meta: wire.SessionInfo{ID: id, Title: id, Directory: dirOf[id]}}
			if busy[id] = rapid.Bool().Draw(t, "busy"); busy[id] {
				ss.Status = store.AgentBusy
			}
			st.Sessions[id] = ss
			mark[id] = rapid.SampledFrom([]store.UnreadKind{store.UnreadNone, store.UnreadActivity, store.UnreadError}).Draw(t, "mark")
			st.TabNav = st.TabNav.Mark(id, mark[id])
		}
		st.TabNav = st.TabNav.WithTabs(items, active)

		// off shows no strip, on and auto show it for one or more tabs (Requirement 8.3).
		want := map[string]bool{prefs.TabsModeOff: false, prefs.TabsModeOn: n >= 1, prefs.TabsModeAuto: n >= 1}[mode]
		if got := tabsHere(st); got != want {
			t.Fatalf("mode %s with %d tabs: strip shown = %v, want %v", mode, n, got, want)
		}

		// Scope directory lists the tabs of the active directory and always the active tab.
		listed := scopedTabs(Tabs{Items: items, Active: active}, st)
		var wantItems []string
		for i, id := range items {
			if scope == prefs.TabsScopeAll || i == active || dirOf[id] == dirOf[items[max(active, 0)]] {
				wantItems = append(wantItems, id)
			}
		}
		if active < 0 {
			wantItems = items
		}
		if !slices.Equal(listed.Items, wantItems) {
			t.Fatalf("scope %s lists %v, want %v", scope, listed.Items, wantItems)
		}
		if active >= 0 {
			if listed.Active < 0 || listed.Active >= len(listed.Items) || listed.Items[listed.Active] != items[active] {
				t.Fatalf("the active tab %q is not the active one of %v (%d)", items[active], listed.Items, listed.Active)
			}
			if scope == prefs.TabsScopeDirectory {
				for _, id := range listed.Items {
					if id != items[active] && dirOf[id] != dirOf[items[active]] {
						t.Fatalf("tab %s of %s listed beside %s", id, dirOf[id], dirOf[items[active]])
					}
				}
			}
		}

		// The glyph of a tab is its number, or one of the four status glyphs.
		for i, id := range listed.Items {
			head := render.Plain(tabHead(st, id, i))
			if indicators == prefs.TabsIndicatorNumbers {
				if !strings.HasSuffix(head, strconv.Itoa(i+1)) {
					t.Fatalf("tab %d head %q does not carry its number", i+1, head)
				}
				continue
			}
			switch {
			case busy[id]:
				if !slices.Contains(render.SpinnerFrames, head) {
					t.Fatalf("busy tab %s head %q is no spinner frame", id, head)
				}
			case mark[id] == store.UnreadError:
				if head != "!" {
					t.Fatalf("error tab %s head %q", id, head)
				}
			case mark[id] == store.UnreadActivity:
				if head != "•" {
					t.Fatalf("activity tab %s head %q", id, head)
				}
			default:
				if head != "○" {
					t.Fatalf("idle tab %s head %q", id, head)
				}
			}
		}
	})
}
