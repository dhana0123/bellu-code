package session

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Leaving the Session_View for the Stats Route_Screen and coming back keeps the
// Timeline scroll position and the Composer text (Requirement 21.2).
func TestStatsRoundTripKeepsTimelineScrollAndComposerText(t *testing.T) {
	var msgs []wire.MessageWithParts
	for i := 1; i <= 60; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		msgs = append(msgs, textMsg(fmt.Sprintf("m%d", i), "s1", role, int64(i), fmt.Sprintf("line number %d of the transcript", i)))
	}
	r := newRig(t, 100, 24, msgs...)
	r.typ("draft text")
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	bottom := r.screen()
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
	before := r.screen()
	if before == bottom {
		t.Fatal("page up did not scroll the timeline")
	}
	r.h.Send(app.RunAction{Action: keys.ActRouteStats})
	if got := r.h.State().Route; got.Kind != store.RoutePage {
		t.Fatalf("route after the stats action: %+v", got)
	}
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	if after := r.screen(); after != before {
		t.Fatalf("screen changed after the round trip\nbefore:\n%s\nafter:\n%s", before, after)
	}
	r.want(t, "draft text")
}
