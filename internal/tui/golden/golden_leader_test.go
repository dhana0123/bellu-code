package golden

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
)

// leaderSizes are the sizes of the leader, which-key and help frames: the
// smallest supported size, the common size and a wide one.
var leaderSizes = []size{{60, 16}, {80, 24}, {140, 40}}

func eachLeaderSize(t *testing.T, name string, fn func(t *testing.T, sz size) *app.Headless) {
	t.Helper()
	for _, sz := range leaderSizes {
		sz := sz
		t.Run(sizeName(sz), func(t *testing.T) {
			check(t, fn(t, sz), sz, name+"_"+sizeName(sz))
		})
	}
}

func leaderApp(t *testing.T, sz size) *app.Headless {
	h := newExtApp(t, sz, false, statefiles.NewMemory())
	openSession(h, chatMessages()...)
	return h
}

// The which-key panel after the leader timeout: every entry with its full title.
func TestLeaderWhichKeyPanel(t *testing.T) {
	eachLeaderSize(t, "leader_which_key", func(t *testing.T, sz size) *app.Headless {
		h := leaderApp(t, sz)
		h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
		h.Advance(keys.LeaderTimeout)
		return h
	})
}

// A pending leader before the timeout: dimmed prompt and no panel.
func TestLeaderPending(t *testing.T) {
	eachLeaderSize(t, "leader_pending", func(t *testing.T, sz size) *app.Headless {
		h := leaderApp(t, sz)
		h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
		return h
	})
}

func TestLeaderHelpDialog(t *testing.T) {
	eachLeaderSize(t, "leader_help", func(t *testing.T, sz size) *app.Headless {
		h := leaderApp(t, sz)
		h.Send(app.RunAction{Action: keys.ActHelp})
		return h
	})
}

func TestLeaderMigrationNoteDialog(t *testing.T) {
	eachLeaderSize(t, "leader_migration_note", func(t *testing.T, sz size) *app.Headless {
		h := leaderApp(t, sz)
		h.Send(app.RunAction{Action: keys.ActMigrationNote})
		return h
	})
}
