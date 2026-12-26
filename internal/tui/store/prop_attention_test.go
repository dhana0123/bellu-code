package store_test

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 81: Attention follows kind, focus and preferences
// **Validates: Requirements 21.154, 21.155, 21.156**
func TestPropAttentionFollowsKindFocusAndPreferences(t *testing.T) {
	kindsAll := []string{store.NotifyTurnDone, store.NotifyPermission, store.NotifyQuestion, store.NotifyError, store.NotifySubagentDone}
	termtest.Check(t, func(rt *rapid.T) {
		kind := rapid.SampledFrom(kindsAll).Draw(rt, "kind")
		focused := rapid.Bool().Draw(rt, "focused")
		when := rapid.SampledFrom([]string{"blurred", "focused", "always"}).Draw(rt, "when")
		sound := rapid.Bool().Draw(rt, "sound")
		var enabled []string
		for _, k := range kindsAll {
			if rapid.Bool().Draw(rt, "enable "+k) {
				enabled = append(enabled, k)
			}
		}
		s := attentionState(t, when, sound, focused, enabled...)
		s.SessionList = []store.SessionSummary{{ID: "child", Title: "child", ParentID: "root"}, {ID: "root", Title: "root"}}
		s.Route = store.Route{Kind: store.RouteSession, SessionID: "other"}

		var msg store.Msg
		switch kind {
		case store.NotifyTurnDone:
			msg = store.SessionIdle{Data: wire.SessionIdleData{SessionID: "root"}}
		case store.NotifySubagentDone:
			msg = store.SessionIdle{Data: wire.SessionIdleData{SessionID: "child"}}
		case store.NotifyError:
			msg = store.SessionError{Data: wire.SessionErrorData{SessionID: "root"}}
		case store.NotifyPermission:
			msg = store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "root"}}
		case store.NotifyQuestion:
			msg = store.QuestionAsked{Data: wire.QuestionRequest{ID: "q1", SessionID: "root"}}
		}
		next, effs := store.Reduce(s, msg)

		var notify, sounds, bells int
		for _, e := range effs {
			switch e.Kind {
			case store.EffNotify:
				notify++
			case store.EffSound:
				sounds++
				if e.Args["event"] != store.SoundEvent(kind) {
					rt.Fatalf("sound event %q for kind %s", e.Args["event"], kind)
				}
			case store.EffBell:
				bells++
			}
		}
		isEnabled := false
		for _, k := range enabled {
			isEnabled = isEnabled || k == kind
		}
		matches := when == "always" || (when == "blurred" && !focused) || (when == "focused" && focused)
		raised := isEnabled && matches

		if (notify == 1) != raised || notify > 1 {
			rt.Fatalf("kind %s enabled=%v when=%s focused=%v: %d notifications, want raised=%v", kind, isEnabled, when, focused, notify, raised)
		}
		if wantSound := raised && sound; (sounds == 1) != wantSound || sounds > 1 {
			rt.Fatalf("kind %s raised=%v sound pref=%v: %d sounds", kind, raised, sound, sounds)
		}
		if store.AttentionRaised(s, kind) != raised {
			rt.Fatalf("AttentionRaised = %v, want %v", store.AttentionRaised(s, kind), raised)
		}
		// A request that waits while the terminal is unfocused rings the bell
		// once unless its notification is raised (it carries the bell).
		request := kind == store.NotifyPermission || kind == store.NotifyQuestion
		wantBell := request && !focused && !raised
		if (bells == 1) != wantBell || bells > 1 {
			rt.Fatalf("kind %s: %d bells, want %v (focused=%v raised=%v)", kind, bells, wantBell, focused, raised)
		}
		if request {
			if got, want := store.AttentionPending(next), !focused; got != want {
				rt.Fatalf("AttentionPending = %v, want %v", got, want)
			}
		}
	})
}
