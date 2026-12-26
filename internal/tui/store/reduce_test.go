package store

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func openState(id string) State {
	s := NewState()
	s.Route = Route{Kind: RouteSession, SessionID: id}
	s, _ = Reduce(s, MessagesLoaded{SessionID: id})
	return s
}

func textPart(id, msg, sess string, ord int, text string) wire.Part {
	d, _ := json.Marshal(map[string]string{"text": text})
	return wire.Part{ID: id, MessageID: msg, SessionID: sess, Ordinal: ord, Type: wire.PartText, Data: d}
}

func kinds(e []Effect) []EffectKind {
	var k []EffectKind
	for _, x := range e {
		k = append(k, x.Kind)
	}
	return k
}

func TestConnectedAndHeartbeat(t *testing.T) {
	s, eff := Reduce(NewState(), ServerConnected{})
	if !s.Connected() || !reflect.DeepEqual(kinds(eff), []EffectKind{EffLoadPermissions, EffLoadQuestions}) {
		t.Fatalf("%v %v", s.Conn, eff)
	}
	s, eff = Reduce(s, ServerHeartbeat{At: 42})
	if s.Setup.LastHeartbeat != 42 || eff != nil {
		t.Fatal("heartbeat")
	}
}

func TestDeltaAppendInOrderAndFullPartOverwrites(t *testing.T) {
	s := openState("s")
	for _, d := range []string{"he", "llo", " ", "world"} {
		s, _ = Reduce(s, PartDelta{Kind: DeltaText, Data: wire.PartDeltaData{SessionID: "s", MessageID: "m", PartID: "p", Delta: d}})
	}
	p := s.Sessions["s"].Messages["m"].Parts[0]
	if p.Part.Text() != "hello world" {
		t.Fatalf("got %q", p.Part.Text())
	}
	s, _ = Reduce(s, PartUpdated{Data: wire.PartUpdatedData{Part: textPart("p", "m", "s", 0, "final")}})
	p2 := s.Sessions["s"].Messages["m"].Parts[0]
	if p2.Part.Text() != "final" || p2.Version <= p.Version {
		t.Fatalf("got %q v%d->v%d", p2.Part.Text(), p.Version, p2.Version)
	}
}

func TestSingleRowDirty(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, MessageUpdated{Data: wire.MessageUpdatedData{Message: wire.Message{ID: "a", SessionID: "s", Seq: 1}}})
	s, _ = Reduce(s, MessageUpdated{Data: wire.MessageUpdatedData{Message: wire.Message{ID: "b", SessionID: "s", Seq: 2}}})
	before := s
	va, vb := s.Sessions["s"].Messages["a"].Version, s.Sessions["s"].Messages["b"].Version
	s, _ = Reduce(s, PartUpdated{Data: wire.PartUpdatedData{Part: textPart("p", "b", "s", 0, "x")}})
	if s.Sessions["s"].Messages["a"].Version != va || s.Sessions["s"].Messages["b"].Version == vb {
		t.Fatal("only row b may change")
	}
	if len(before.Sessions["s"].Messages["b"].Parts) != 0 {
		t.Fatal("input state was mutated")
	}
	s, _ = Reduce(s, MessageRemoved{Data: wire.MessageRemovedData{SessionID: "s", MessageID: "a"}})
	if got := s.Sessions["s"].Order; !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("order %v", got)
	}
}

func TestMessageOrderBySeq(t *testing.T) {
	s := openState("s")
	for _, x := range []struct {
		id  string
		seq int64
	}{{"c", 3}, {"a", 1}, {"b", 2}} {
		s, _ = Reduce(s, MessageUpdated{Data: wire.MessageUpdatedData{Message: wire.Message{ID: x.id, SessionID: "s", Seq: x.seq}}})
	}
	if got := s.Sessions["s"].Order; !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("order %v", got)
	}
}

func TestResyncAndReloadRetry(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, PartUpdated{Data: wire.PartUpdatedData{Part: textPart("p", "m", "s", 0, "keep")}})
	s, eff := Reduce(s, ServerResync{})
	want := []EffectKind{EffLoadMessages, EffLoadPermissions, EffLoadQuestions, EffLoadSessions}
	if !reflect.DeepEqual(kinds(eff), want) {
		t.Fatalf("effects %v", kinds(eff))
	}
	for attempt := 1; attempt <= 3; attempt++ {
		var e []Effect
		s, e = Reduce(s, MessagesLoadFailed{SessionID: "s", Attempt: attempt, Reason: "boom"})
		var retry *Effect
		for i := range e {
			if e[i].Kind == EffRetryLoad {
				retry = &e[i]
			}
		}
		if retry == nil || retry.Args["delay_ms"] != "2000" {
			t.Fatalf("attempt %d: %v", attempt, e)
		}
		if s.Sessions["s"].Messages["m"].Parts[0].Part.Text() != "keep" {
			t.Fatal("prior timeline lost")
		}
	}
	s, e := Reduce(s, MessagesLoadFailed{SessionID: "s", Attempt: 4})
	for _, x := range e {
		if x.Kind == EffRetryLoad {
			t.Fatal("no retry after 3")
		}
	}
	if s.Sessions["s"].Loading != LoadFailed || len(s.Sessions["s"].Messages) != 1 {
		t.Fatal("failed state must keep timeline")
	}
	s, _ = Reduce(s, MessagesLoaded{SessionID: "s", Messages: []wire.MessageWithParts{{Message: wire.Message{ID: "z", SessionID: "s"}}}})
	if s.Sessions["s"].Loading != LoadLoaded || !reflect.DeepEqual(s.Sessions["s"].Order, []string{"z"}) {
		t.Fatal("reload replaces timeline")
	}
}

func TestSessionErrorToastTruncated(t *testing.T) {
	s := openState("s")
	raw, _ := json.Marshal(strings.Repeat("é", 500))
	s, eff := Reduce(s, SessionError{Data: wire.SessionErrorData{SessionID: "s", Error: raw}, At: 10})
	if len(s.Toasts) != 1 || s.Toasts[0].Level != ToastError || len([]rune(s.Toasts[0].Text)) != 200 || len(eff) != 0 {
		t.Fatalf("%+v %v", s.Toasts, eff)
	}
	if s.Sessions["s"].Status != AgentError || len([]rune(s.Sessions["s"].Errors[0].Text)) != 500 {
		t.Fatal("error row keeps full text")
	}
}

func TestToastBound(t *testing.T) {
	s := NewState()
	s, _ = pushToast(s, ToastError, "e", 0)
	for i := 0; i < 4; i++ {
		s, _ = pushToast(s, ToastInfo, "i", 0)
	}
	if len(s.Toasts) != 3 || s.Toasts[0].Level != ToastError {
		t.Fatalf("%+v", s.Toasts)
	}
}

func TestIdleToastOnlyForOtherSessions(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, SessionIdle{Data: wire.SessionIdleData{SessionID: "s"}})
	if len(s.Toasts) != 0 {
		t.Fatal("no toast for open session")
	}
	s, eff := Reduce(s, SessionIdle{Data: wire.SessionIdleData{SessionID: "other"}})
	if len(s.Toasts) != 1 || !strings.Contains(s.Toasts[0].Text, "other") || len(eff) != 1 {
		t.Fatalf("%+v", s.Toasts)
	}
}

func TestSessionCreatedDeleted(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "s", Title: "T", TimeUpdated: 1}}})
	s, _ = Reduce(s, SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "n", TimeUpdated: 5}}})
	if len(s.SessionList) != 2 || s.SessionList[0].ID != "n" {
		t.Fatalf("%+v", s.SessionList)
	}
	s, _ = Reduce(s, SessionDeleted{Data: wire.SessionDeletedData{SessionID: "s"}})
	if s.Route.Kind != RouteHome || s.Sessions["s"] != nil || len(s.SessionList) != 1 {
		t.Fatalf("%+v", s.Route)
	}
}

func TestPromptQueues(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, PermissionRequested{Data: wire.PermissionRequest{ID: "1", SessionID: "s"}})
	s, _ = Reduce(s, PermissionRequested{Data: wire.PermissionRequest{ID: "2", SessionID: "x"}})
	s, _ = Reduce(s, QuestionAsked{Data: wire.QuestionRequest{ID: "q", SessionID: "s"}})
	if s.PendingCount("s") != 2 || s.PendingCount("x") != 1 || s.SessionStatus("s") != AgentWaitingPermission {
		t.Fatalf("%v %v", s.Pending, s.SessionStatus("s"))
	}
	if p, _ := s.FirstPermission(); p.ID != "1" {
		t.Fatal("arrival order")
	}
	s, _ = Reduce(s, PermissionReplied{Data: wire.PermissionRepliedData{ID: "1"}})
	if s.SessionStatus("s") != AgentWaitingAnswer || s.PendingCount("s") != 1 {
		t.Fatal("after permission reply")
	}
	s, _ = Reduce(s, QuestionReplied{Data: wire.QuestionRepliedData{ID: "q"}})
	if s.PendingCount("s") != 0 || s.SessionStatus("s") != AgentBusy {
		t.Fatal("after question reply")
	}
	// A load replaces a prompt with the same id and keeps event-only ones.
	s, _ = Reduce(s, PermissionsLoaded{Requests: []wire.PermissionRequest{{ID: "2", SessionID: "x", Tool: "new"}, {ID: "3", SessionID: "x"}}})
	if len(s.Prompts.Permissions) != 2 || s.Prompts.Permissions[0].Tool != "new" {
		t.Fatalf("%+v", s.Prompts.Permissions)
	}
}

func TestToolOutputDeltaAndUnknownIgnored(t *testing.T) {
	s := openState("s")
	s, _ = Reduce(s, ToolInputStarted{Data: wire.ToolInputStartedData{SessionID: "s", MessageID: "m", PartID: "t", Tool: "bash"}})
	for _, d := range []string{"a", "b"} {
		s, _ = Reduce(s, PartDelta{Kind: DeltaToolOutput, Data: wire.PartDeltaData{SessionID: "s", MessageID: "m", PartID: "t", Delta: d}})
	}
	tp, ok := s.Sessions["s"].Messages["m"].Parts[0].ToolPartOf()
	if !ok || tp.Tool != "bash" || string(tp.Output) != `"ab"` {
		t.Fatalf("%+v", tp)
	}
	s2, e := Reduce(s, UnknownEvent{Type: "zzz"})
	if !reflect.DeepEqual(s, s2) || e != nil {
		t.Fatal("unknown event must be ignored")
	}
}

func TestDecodeAndFromAPI(t *testing.T) {
	m, err := Decode("text.delta", json.RawMessage(`{"session_id":"s","message_id":"m","part_id":"p","delta":"x","extra":1}`), 0)
	if d, ok := m.(PartDelta); err != nil || !ok || d.Kind != DeltaText || d.Data.Delta != "x" {
		t.Fatalf("%#v %v", m, err)
	}
	if _, err := Decode("session.idle", json.RawMessage(`{`), 0); err == nil {
		t.Fatal("bad payload must fail")
	}
	if m, _ := Decode("config.updated", nil, 0); m != (UnknownEvent{Type: "config.updated"}) {
		t.Fatalf("%#v", m)
	}
	if m, ok := FromAPI(api.StreamConnMsg{State: api.StreamConnected}, 0); !ok || m.(ConnChanged).State != ConnConnected {
		t.Fatal("conn")
	}
	if m, ok := FromAPI(api.EventMsg{Type: "server.heartbeat"}, 7); !ok || m.(ServerHeartbeat).At != 7 {
		t.Fatal("heartbeat")
	}
	if m, ok := FromAPI(api.UnknownEvent{Type: "q"}, 0); !ok || m.(UnknownEvent).Type != "q" {
		t.Fatal("unknown")
	}
	if _, ok := FromAPI(42, 0); ok {
		t.Fatal("other values")
	}
}
