package component

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func enableNotifications(kinds ...string) func(*prefs.Prefs) {
	return func(p *prefs.Prefs) {
		p.Notifications = map[string]bool{}
		for _, k := range kinds {
			p.Notifications[k] = true
		}
	}
}

func permissionFor(session, id string) store.Msg {
	return store.PermissionRequested{Data: wire.PermissionRequest{ID: id, SessionID: session, Tool: "shell", Target: "ls"}}
}

func questionFor(session, id string) store.Msg {
	return store.QuestionAsked{Data: wire.QuestionRequest{ID: id, SessionID: session, Kind: "question",
		Items: []wire.QuestionItem{{Header: "Pick", Options: []wire.Option{{Label: "A"}}}}}}
}

func idle(session string) store.Msg {
	return store.SessionIdle{Data: wire.SessionIdleData{SessionID: session}}
}

// Requirement 13.10: one notification per event while the terminal is
// unfocused and the user enabled that kind; none while focused or disabled.
func TestTerminalNotificationsOnlyWhenEnabledAndUnfocused(t *testing.T) {
	r := newRig(t, rigOpts{route: session1(), prefs: enableNotifications(store.NotifyTurnDone, store.NotifyPermission, store.NotifyQuestion)})
	r.h.SendAll(idle("s1"), permissionFor("s1", "p0"), questionFor("s1", "q0"))
	if n := r.notes.all(); len(n) != 0 {
		t.Fatalf("notified while focused: %v", n)
	}
	r.h.Send(tea.BlurMsg{})
	r.h.Send(idle("s1"))
	r.h.Send(permissionFor("s1", "p1"))
	r.h.Send(questionFor("s1", "q1"))
	got := r.notes.all()
	if len(got) != 3 {
		t.Fatalf("want one notification per event, got %v", got)
	}
	for i, want := range []string{"finished", "needs permission", "needs an answer"} {
		if !strings.Contains(got[i], "Work") || !strings.Contains(got[i], want) {
			t.Fatalf("notification %d = %q", i, got[i])
		}
	}
	// A repeated request with the same id is an update, not a new event.
	r.h.Send(permissionFor("s1", "p1"))
	if n := len(r.notes.all()); n != 3 {
		t.Fatalf("duplicate notified: %d", n)
	}
	r.h.Send(tea.FocusMsg{})
	r.h.Send(idle("s1"))
	if n := len(r.notes.all()); n != 3 {
		t.Fatalf("notified after focus returned: %d", n)
	}
}

func TestNotificationsDisabledByDefaultAndPerKind(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.h.Send(tea.BlurMsg{})
	r.h.SendAll(idle("s1"), permissionFor("s1", "p1"))
	if n := r.notes.all(); len(n) != 0 {
		t.Fatalf("notified with notifications off: %v", n)
	}
	r2 := newRig(t, rigOpts{route: session1(), prefs: enableNotifications(store.NotifyPermission)})
	r2.h.Send(tea.BlurMsg{})
	r2.h.SendAll(idle("s1"), permissionFor("s1", "p1"))
	if n := r2.notes.all(); len(n) != 1 || !strings.Contains(n[0], "needs permission") {
		t.Fatalf("notifications %v", n)
	}
}

// Requirement 13.9: a session other than the open one shows a toast with its title.
func TestOtherSessionToastsNameTheSession(t *testing.T) {
	r := newRig(t, rigOpts{route: session1()})
	r.h.Send(idle("s2"))
	r.want("Other finished")
	r.h.Send(permissionFor("s2", "p9"))
	r.want("Other needs permission")
	r.h.Send(questionFor("s2", "q9"))
	r.want("Other needs an answer")
}
