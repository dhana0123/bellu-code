package golden

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The session screen: the jump control under the Timeline, the Prompt_Footer while the
// agent runs, and the subagent session without a sidebar (Requirement 8).

func longChat() []wire.MessageWithParts {
	var out []wire.MessageWithParts
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("m%d", i+1)
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		out = append(out, message(id, role, int64(i+1), text("p"+id, id, fmt.Sprintf("Line %d of a long conversation.", i+1))))
	}
	return out
}

// noTabsStrip hides the tab strip: the tab of a busy session shows a spinner
// that follows the wall clock, which a golden frame cannot hold.
var noTabsStrip = ext23Opts{prefs: map[string]any{prefs.KeyTabsMode: "off"}}

func TestSessionJumpToLatest(t *testing.T) {
	eachSizeIn(t, sessionSizes, "session_jump_to_latest", func(t *testing.T, sz size) *app.Headless {
		h := newApp(t, sz)
		openSession(h, longChat()...)
		h.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
		return h
	})
}

func TestSessionRunningFooter(t *testing.T) {
	busy := sessionInfos[0]
	busy.Busy = true
	busy.Cost = 0.42
	busy.TokensCacheRead = 1500
	child := wire.SessionInfo{ID: "s9", Title: "explore", ProjectID: "p1", Agent: "explore", Directory: fixedDir,
		ParentID: session1, Busy: true, Cost: 0.05, TimeCreated: baseMS - 1000, TimeUpdated: baseMS - 500}
	eachSizeIn(t, sessionSizes, "session_running_footer", func(t *testing.T, sz size) *app.Headless {
		h := newExt23App(t, sz, noTabsStrip)
		openSession(h, chatMessages()...)
		h.SendAll(
			store.SessionCreated{Data: wire.SessionData{Session: child}},
			store.SessionUpdated{Data: wire.SessionData{Session: busy}},
		)
		return h
	})
	eachSizeIn(t, sessionSizes, "session_interrupt_armed", func(t *testing.T, sz size) *app.Headless {
		h := newExt23App(t, sz, noTabsStrip)
		openSession(h, chatMessages()...)
		h.Send(store.SessionUpdated{Data: wire.SessionData{Session: busy}})
		h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		return h
	})
}

func TestSessionSubagentHasNoSidebar(t *testing.T) {
	child := wire.SessionInfo{ID: "s9", Title: "explore", ProjectID: "p1", Agent: "explore", Directory: fixedDir,
		ParentID: session1, TimeCreated: baseMS - 1000, TimeUpdated: baseMS - 500}
	eachSizeIn(t, []size{{140, 40}}, "session_subagent", func(t *testing.T, sz size) *app.Headless {
		h := newApp(t, sz)
		openSession(h, chatMessages()...)
		h.SendAll(
			store.SessionCreated{Data: wire.SessionData{Session: child}},
			store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s9"}},
		)
		return h
	})
}
