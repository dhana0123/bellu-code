package store_test

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func attentionState(t *testing.T, when string, sound bool, focused bool, kinds ...string) store.State {
	t.Helper()
	s := store.NewState()
	s.Focused = focused
	s.Prefs.Notifications = map[string]bool{}
	for _, k := range kinds {
		s.Prefs.Notifications[k] = true
	}
	section := map[string]any{"attention": map[string]any{"when": when, "sound": sound, "volume": 0.4}}
	p, warns := prefs.Load(section, nil)
	if len(warns) != 0 {
		t.Fatal(warns)
	}
	s.Prefs.Ext = p.Ext
	return s
}

func kinds(effs []store.Effect) string {
	var out []string
	for _, e := range effs {
		out = append(out, string(e.Kind))
	}
	return strings.Join(out, ",")
}

func TestAttentionWhenGatesNotificationAndSound(t *testing.T) {
	all := []string{store.NotifyTurnDone, store.NotifyPermission, store.NotifyQuestion, store.NotifyError, store.NotifySubagentDone}
	for _, c := range []struct {
		when    string
		focused bool
		sound   bool
		want    string
	}{
		{"blurred", false, false, "notify"},
		{"blurred", false, true, "notify,attention_sound"},
		{"blurred", true, true, ""},
		{"focused", true, true, "notify,attention_sound"},
		{"focused", false, true, ""},
		{"always", true, false, "notify"},
		{"always", false, true, "notify,attention_sound"},
	} {
		s := attentionState(t, c.when, c.sound, c.focused, all...)
		s.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
		_, effs := store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "s1"}})
		var got []store.Effect
		for _, e := range effs {
			if e.Kind == store.EffNotify || e.Kind == store.EffSound {
				got = append(got, e)
			}
		}
		if kinds(got) != c.want {
			t.Errorf("%+v: effects %q", c, kinds(got))
		}
		if c.sound && len(got) == 2 && (got[1].Args["event"] != "done" || got[1].Args["volume"] != "0.4") {
			t.Errorf("%+v: sound args %v", c, got[1].Args)
		}
	}
}

func TestAttentionSoundIsPlayedOnlyForANotifiedEvent(t *testing.T) {
	s := attentionState(t, "blurred", true, false) // no kind enabled
	_, effs := store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "s1"}})
	if kinds(effs) != "" && strings.Contains(kinds(effs), "attention_sound") {
		t.Fatalf("sound without a notification: %q", kinds(effs))
	}
}

func TestAttentionEventsHaveTheirSound(t *testing.T) {
	s := attentionState(t, "blurred", true, false, store.NotifyError, store.NotifySubagentDone, store.NotifyPermission, store.NotifyQuestion)
	s.SessionList = []store.SessionSummary{{ID: "child", Title: "child", ParentID: "root"}}
	_, effs := store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "child"}})
	if ev := soundEvent(effs); ev != "subagent_done" {
		t.Errorf("child idle: %q", ev)
	}
	_, effs = store.Reduce(s, store.SessionError{Data: wire.SessionErrorData{SessionID: "root"}})
	if ev := soundEvent(effs); ev != "error" {
		t.Errorf("error: %q", ev)
	}
	_, effs = store.Reduce(s, store.PermissionRequested{Data: wire.PermissionRequest{ID: "p", SessionID: "root"}})
	if ev := soundEvent(effs); ev != "permission" {
		t.Errorf("permission: %q", ev)
	}
	_, effs = store.Reduce(s, store.QuestionAsked{Data: wire.QuestionRequest{ID: "q", SessionID: "root"}})
	if ev := soundEvent(effs); ev != "question" {
		t.Errorf("question: %q", ev)
	}
}

func soundEvent(effs []store.Effect) string {
	for _, e := range effs {
		if e.Kind == store.EffSound {
			return e.Args["event"]
		}
	}
	return ""
}

func TestUnfocusedRequestRingsTheBellWhenNoNotificationIsRaised(t *testing.T) {
	s := attentionState(t, "blurred", false, false) // notifications off
	_, effs := store.Reduce(s, store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "s"}})
	var bells []store.Effect
	for _, e := range effs {
		if e.Kind == store.EffBell {
			bells = append(bells, e)
		}
	}
	if len(bells) != 1 || bells[0].Args["id"] != "permission:p1" {
		t.Fatalf("bells %v", bells)
	}
	_, effs = store.Reduce(s, store.QuestionAsked{Data: wire.QuestionRequest{ID: "q1", SessionID: "s"}})
	if !strings.Contains(kinds(effs), "attention_bell") {
		t.Fatalf("question: %q", kinds(effs))
	}
	// Focused: no bell. Notification raised: the notification carries the bell.
	s.Focused = true
	_, effs = store.Reduce(s, store.PermissionRequested{Data: wire.PermissionRequest{ID: "p2", SessionID: "s"}})
	if strings.Contains(kinds(effs), "attention_bell") {
		t.Fatal("bell while focused")
	}
	s = attentionState(t, "blurred", false, false, store.NotifyPermission)
	_, effs = store.Reduce(s, store.PermissionRequested{Data: wire.PermissionRequest{ID: "p3", SessionID: "s"}})
	if strings.Contains(kinds(effs), "attention_bell") || !strings.Contains(kinds(effs), "notify") {
		t.Fatalf("raised: %q", kinds(effs))
	}
}

func TestAttentionPending(t *testing.T) {
	s := store.NewState()
	s.Focused = false
	if store.AttentionPending(s) {
		t.Fatal("nothing pending")
	}
	s, _ = store.Reduce(s, store.PermissionRequested{Data: wire.PermissionRequest{ID: "p", SessionID: "s"}})
	if !store.AttentionPending(s) {
		t.Fatal("unfocused with a pending request")
	}
	s.Focused = true
	if store.AttentionPending(s) {
		t.Fatal("focus removes the prefix")
	}
	s.Focused = false
	s, _ = store.Reduce(s, store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "p", SessionID: "s"}})
	if store.AttentionPending(s) {
		t.Fatal("answering removes the prefix")
	}
}
