package store_test

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func ntCountNotify(effs []store.Effect) int {
	n := 0
	for _, e := range effs {
		if e.Kind == store.EffNotify {
			n++
		}
	}
	return n
}

// Feature: bellu-code-tui, Property 43: Notifications fire only while the terminal is unfocused
// **Validates: Requirements 13.10**
func TestPropNotificationGating(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		s := store.NewState()
		s.Prefs.Notifications = map[string]bool{}
		for _, k := range []string{store.NotifyTurnDone, store.NotifyPermission, store.NotifyQuestion} {
			s.Prefs.Notifications[k] = rapid.Bool().Draw(rt, "enable-"+k)
		}
		pendingP, pendingQ := map[string]bool{}, map[string]bool{}
		n := rapid.IntRange(1, 50).Draw(rt, "n")
		for i := 0; i < n; i++ {
			var effs []store.Effect
			want := 0
			switch rapid.IntRange(0, 4).Draw(rt, "op") {
			case 0: // focus change (the app model applies it to State.Focused)
				s.Focused = rapid.Bool().Draw(rt, "focused")
				continue
			case 1:
				sid := fmt.Sprintf("s%d", rapid.IntRange(0, 2).Draw(rt, "isid"))
				s, effs = store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: sid}})
				want = 1
				if !s.Prefs.Notifications[store.NotifyTurnDone] {
					want = 0
				}
			case 2:
				id := fmt.Sprintf("p%d", rapid.IntRange(0, 3).Draw(rt, "pid"))
				p := wire.PermissionRequest{ID: id, SessionID: fmt.Sprintf("s%d", rapid.IntRange(0, 2).Draw(rt, "psid")), Tool: "bash", Target: "x"}
				fresh := !pendingP[id]
				pendingP[id] = true
				s, effs = store.Reduce(s, store.PermissionRequested{Data: p})
				if fresh && s.Prefs.Notifications[store.NotifyPermission] {
					want = 1
				}
			case 3:
				id := fmt.Sprintf("q%d", rapid.IntRange(0, 3).Draw(rt, "qid"))
				q := wire.QuestionRequest{ID: id, SessionID: fmt.Sprintf("s%d", rapid.IntRange(0, 2).Draw(rt, "qsid")), Kind: "ask"}
				fresh := !pendingQ[id]
				pendingQ[id] = true
				s, effs = store.Reduce(s, store.QuestionAsked{Data: q})
				if fresh && s.Prefs.Notifications[store.NotifyQuestion] {
					want = 1
				}
			case 4: // reply frees the id so a later request with it is new again
				if rapid.Bool().Draw(rt, "which") {
					id := fmt.Sprintf("p%d", rapid.IntRange(0, 3).Draw(rt, "rpid"))
					delete(pendingP, id)
					s, effs = store.Reduce(s, store.PermissionReplied{Data: wire.PermissionRepliedData{ID: id, Reply: wire.ReplyAllowOnce}})
				} else {
					id := fmt.Sprintf("q%d", rapid.IntRange(0, 3).Draw(rt, "rqid"))
					delete(pendingQ, id)
					s, effs = store.Reduce(s, store.QuestionReplied{Data: wire.QuestionRepliedData{ID: id}})
				}
			}
			if s.Focused {
				want = 0
			}
			if got := ntCountNotify(effs); got != want {
				rt.Fatalf("step %d focused=%v: notify effects = %d, want %d", i, s.Focused, got, want)
			}
		}
	})
}
