package session

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Requirement 8.5: the Timeline is padded by 2 columns, 1 below 44 columns.
func TestTimelinePaddingByWidth(t *testing.T) {
	for _, c := range []struct{ w, col int }{{100, 2}, {44, 2}, {43, 1}, {30, 1}} {
		v := New(Deps{Profile: theme.Profile{NoColor: true}})
		st := store.NewState()
		st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
		st.Sessions["s1"] = &store.SessionState{Meta: wire.SessionInfo{ID: "s1"}, Loading: store.LoadLoaded}
		st.Prefs.Ext = map[string]any{prefs.KeySessionHeader: false}
		env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
		rows := v.Render(env, c.w, 20)
		if got := strings.Index(rows[0], "This session"); got != c.col {
			t.Errorf("width %d: text at column %d, want %d: %q", c.w, got, c.col, rows[0])
		}
	}
}

// Requirement 8.6: loading text under the Timeline while the history loads.
func TestLoadingHistoryRow(t *testing.T) {
	v := New(Deps{Profile: theme.Profile{NoColor: true}})
	st := store.NewState()
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	st.Sessions["s1"] = &store.SessionState{Meta: wire.SessionInfo{ID: "s1"}, Loading: store.LoadLoading}
	env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	if s := strings.Join(v.Render(env, 100, 20), "\n"); !strings.Contains(s, HistoryText) {
		t.Fatalf("no loading row:\n%s", s)
	}
}

// Requirement 8.6: the jump control shows while scrolled away and a click scrolls to the end.
func TestJumpToLatestShowsAndClicks(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	r.wantNot(t, JumpText)
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyHome})
	r.want(t, JumpText)
	rows := r.rows()
	y, x := -1, -1
	for i, l := range rows {
		if j := strings.Index(l, JumpText); j >= 0 {
			y, x = i, len([]rune(l[:j]))+1
		}
	}
	if y < 0 {
		t.Fatalf("no jump row:\n%s", r.screen())
	}
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.wantNot(t, JumpText)
	r.want(t, "line 60")
}

// Requirements 8.9 and 8.10: the Prompt_Footer shows the usage and, when empty, the hints.
func TestPromptFooterUsageAndHints(t *testing.T) {
	r := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "hi"))
	r.want(t, "shift+tab agents") // the usage is in the title row, so the hints show
	e := newRig(t, 100, 20)
	e.h.Send(store.SessionUpdated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "s1", Title: "Work", Agent: "build"}}})
	e.want(t, "ctrl+t variants  shift+tab agents  ctrl+p commands")
	off := newRigPrefs(t, 100, 20, map[string]any{prefs.KeyShortcutHints: false})
	off.h.Send(store.SessionUpdated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "s1", Title: "Work", Agent: "build"}}})
	off.wantNot(t, "shift+tab agents")
}

// Requirement 8.7: `down` on an empty prompt opens the Composer top slot.
func TestDownOpensComposerTopSlot(t *testing.T) {
	panels.ResetJobTabs()
	t.Cleanup(panels.ResetJobTabs)
	r := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "hi"))
	r.wantNot(t, "esc close")
	r.down()
	r.want(t, "esc close")
}

// Requirement 8.8: `esc interrupt` while running, no "Interrupting" row.
func TestInterruptWording(t *testing.T) {
	r := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "go"))
	busy(r)
	r.want(t, "esc interrupt")
	r.wantNot(t, "again to interrupt")
	a := newRig(t, 100, 20, textMsg("m1", "s1", "user", 1, "go"))
	busy(a)
	a.esc()
	a.want(t, "esc again to interrupt")
	a.wantNot(t, "Interrupting")
}
