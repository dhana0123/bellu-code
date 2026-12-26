package store

import (
	"encoding/json"
	"reflect"
	"testing"
)

// evApply decodes one Event_Stream event with Decode and reduces it.
func evApply(t *testing.T, s State, typ, data string) (State, []Effect) {
	t.Helper()
	m, err := Decode(typ, json.RawMessage(data), 1000)
	if err != nil {
		t.Fatalf("Decode(%s): %v", typ, err)
	}
	return Reduce(s, m)
}

func evSessionJSON(id, title string, updated int64) string {
	b, _ := json.Marshal(map[string]any{"session": map[string]any{"id": id, "title": title, "time_updated": updated}})
	return string(b)
}

func TestReduceEvent_server_connected(t *testing.T) {
	s, eff := evApply(t, NewState(), "server.connected", `{}`)
	if !s.Connected() {
		t.Fatalf("conn = %v", s.Conn)
	}
	if got := kinds(eff); !reflect.DeepEqual(got, []EffectKind{EffLoadPermissions, EffLoadQuestions}) {
		t.Fatalf("effects %v", got)
	}
}

func TestReduceEvent_server_heartbeat(t *testing.T) {
	s, eff := evApply(t, NewState(), "server.heartbeat", `{}`)
	if s.Setup.LastHeartbeat != 1000 || eff != nil {
		t.Fatalf("heartbeat %d effects %v", s.Setup.LastHeartbeat, eff)
	}
}

func TestReduceEvent_server_resync(t *testing.T) {
	s := openState("s")
	s, eff := evApply(t, s, "server.resync", `{}`)
	if s.Sessions["s"].Loading != LoadLoading {
		t.Fatalf("loading = %v", s.Sessions["s"].Loading)
	}
	want := []EffectKind{EffLoadMessages, EffLoadPermissions, EffLoadQuestions, EffLoadSessions}
	if got := kinds(eff); !reflect.DeepEqual(got, want) {
		t.Fatalf("effects %v", got)
	}
	if eff[0].Args["session_id"] != "s" {
		t.Fatalf("args %v", eff[0].Args)
	}
	// Off a session route only the lists reload.
	_, eff = evApply(t, NewState(), "server.resync", ``)
	if got := kinds(eff); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("home effects %v", got)
	}
}

func TestReduceEvent_session_created(t *testing.T) {
	s, eff := evApply(t, NewState(), "session.created", evSessionJSON("a", "First", 5))
	if eff != nil || len(s.SessionList) != 1 || s.SessionList[0].ID != "a" || s.SessionList[0].Title != "First" {
		t.Fatalf("list %+v effects %v", s.SessionList, eff)
	}
}

func TestReduceEvent_session_deleted(t *testing.T) {
	s := openState("a")
	s, _ = evApply(t, s, "session.created", evSessionJSON("a", "First", 5))
	s, _ = evApply(t, s, "permission.requested", `{"id":"p1","session_id":"a","tool":"bash","target":"ls"}`)
	s, eff := evApply(t, s, "session.deleted", `{"session_id":"a"}`)
	if eff != nil || len(s.SessionList) != 0 || s.Sessions["a"] != nil {
		t.Fatalf("list %v sessions %v effects %v", s.SessionList, s.Sessions, eff)
	}
	if s.Route.Kind != RouteHome || len(s.Prompts.Permissions) != 0 || !reflect.DeepEqual(s.Pending, PendingCounts(s.Prompts)) {
		t.Fatalf("route %v prompts %+v", s.Route, s.Prompts)
	}
}

func TestReduceEvent_session_idle(t *testing.T) {
	s := openState("a")
	s.Sessions["a"].Status = AgentBusy
	s, eff := evApply(t, s, "session.idle", `{"session_id":"a","turn_id":"t","outcome":"done"}`)
	if s.Sessions["a"].Status != AgentIdle || s.Sessions["a"].Retry != nil {
		t.Fatalf("status %v", s.Sessions["a"].Status)
	}
	if eff != nil || len(s.Toasts) != 0 { // open session: no toast, notifications off
		t.Fatalf("effects %v toasts %v", eff, s.Toasts)
	}
	// A session that is not open toasts and expires the toast.
	s, eff = evApply(t, NewState(), "session.idle", `{"session_id":"b"}`)
	if len(s.Toasts) != 1 || s.Toasts[0].Text != "b finished" || s.Toasts[0].Level != ToastInfo {
		t.Fatalf("toasts %+v", s.Toasts)
	}
	if got := kinds(eff); !reflect.DeepEqual(got, []EffectKind{EffExpireToast}) {
		t.Fatalf("effects %v", got)
	}
}

func TestReduceEvent_session_error(t *testing.T) {
	s := openState("a")
	s, eff := evApply(t, s, "session.error", `{"session_id":"a","provider_id":"p","model_id":"m","error":{"message":"boom"}}`)
	ss := s.Sessions["a"]
	if ss.Status != AgentError || len(ss.Errors) != 1 {
		t.Fatalf("status %v errors %v", ss.Status, ss.Errors)
	}
	if e := ss.Errors[0]; e.Text != "boom" || e.ProviderID != "p" || e.ModelID != "m" || e.At != 1000 {
		t.Fatalf("row %+v", e)
	}
	if len(s.Toasts) != 1 || s.Toasts[0].Level != ToastError || s.Toasts[0].Text != "boom" || eff != nil {
		t.Fatalf("toasts %+v effects %v", s.Toasts, eff)
	}
}

func TestReduceEvent_message_updated(t *testing.T) {
	s := openState("s")
	s, eff := evApply(t, s, "message.updated", `{"message":{"id":"m2","session_id":"s","seq":2,"role":"assistant"}}`)
	s, _ = evApply(t, s, "message.updated", `{"message":{"id":"m1","session_id":"s","seq":1,"role":"user"}}`)
	ss := s.Sessions["s"]
	if eff != nil || !reflect.DeepEqual(ss.Order, []string{"m1", "m2"}) {
		t.Fatalf("order %v effects %v", ss.Order, eff)
	}
	if ss.Messages["m2"].Meta.Role != "assistant" || ss.Messages["m2"].Version == 0 {
		t.Fatalf("message %+v", ss.Messages["m2"])
	}
	// A session not held and not shown is ignored.
	s2, _ := evApply(t, NewState(), "message.updated", `{"message":{"id":"x","session_id":"other"}}`)
	if len(s2.Sessions) != 0 {
		t.Fatal("event for an unheld session was stored")
	}
}

func TestReduceEvent_message_part_updated(t *testing.T) {
	s := openState("s")
	s, eff := evApply(t, s, "message.part.updated",
		`{"part":{"id":"p","message_id":"m","session_id":"s","ordinal":0,"type":"text","data":{"text":"hi"}}}`)
	s, _ = evApply(t, s, "message.part.updated",
		`{"part":{"id":"p","message_id":"m","session_id":"s","ordinal":0,"type":"text","data":{"text":"hello"}}}`)
	parts := s.Sessions["s"].Messages["m"].Parts
	if eff != nil || len(parts) != 1 || parts[0].Part.Text() != "hello" || parts[0].Version != 2 {
		t.Fatalf("parts %+v effects %v", parts, eff)
	}
}

func TestReduceEvent_message_removed(t *testing.T) {
	s := openState("s")
	s, _ = evApply(t, s, "message.updated", `{"message":{"id":"a","session_id":"s","seq":1}}`)
	s, _ = evApply(t, s, "message.updated", `{"message":{"id":"b","session_id":"s","seq":2}}`)
	s, eff := evApply(t, s, "message.removed", `{"session_id":"s","message_id":"a"}`)
	ss := s.Sessions["s"]
	if eff != nil || !reflect.DeepEqual(ss.Order, []string{"b"}) || ss.Messages["a"] != nil {
		t.Fatalf("order %v effects %v", ss.Order, eff)
	}
}

func TestReduceEvent_permission_requested(t *testing.T) {
	s, eff := evApply(t, NewState(), "permission.requested", `{"id":"p1","session_id":"a","tool":"bash","target":"ls"}`)
	if len(s.Prompts.Permissions) != 1 || s.Prompts.Permissions[0].Tool != "bash" || !reflect.DeepEqual(s.Pending, PendingCounts(s.Prompts)) {
		t.Fatalf("prompts %+v", s.Prompts)
	}
	if len(s.Toasts) != 1 || s.Toasts[0].Level != ToastWarning || s.Toasts[0].Text != "a needs permission" {
		t.Fatalf("toasts %+v", s.Toasts)
	}
	if got := kinds(eff); !reflect.DeepEqual(got, []EffectKind{EffExpireToast}) {
		t.Fatalf("effects %v", got)
	}
	// A repeated request with the same id replaces it without a second toast.
	s, eff = evApply(t, s, "permission.requested", `{"id":"p1","session_id":"a","tool":"bash","target":"pwd"}`)
	if len(s.Prompts.Permissions) != 1 || s.Prompts.Permissions[0].Target != "pwd" || eff != nil || len(s.Toasts) != 1 {
		t.Fatalf("prompts %+v effects %v", s.Prompts, eff)
	}
}

func TestReduceEvent_permission_replied(t *testing.T) {
	s := openState("a")
	s, _ = evApply(t, s, "permission.requested", `{"id":"p1","session_id":"a","tool":"bash","target":"ls"}`)
	if s.Sessions["a"].Status != AgentWaitingPermission {
		t.Fatalf("status %v", s.Sessions["a"].Status)
	}
	s, eff := evApply(t, s, "permission.replied", `{"id":"p1","session_id":"a","reply":"allow-once"}`)
	if eff != nil || len(s.Prompts.Permissions) != 0 || s.Sessions["a"].Status != AgentBusy {
		t.Fatalf("prompts %+v status %v effects %v", s.Prompts, s.Sessions["a"].Status, eff)
	}
}

func TestReduceEvent_question_asked(t *testing.T) {
	s, eff := evApply(t, NewState(), "question.asked", `{"id":"q1","session_id":"a","kind":"ask","items":[]}`)
	if len(s.Prompts.Questions) != 1 || s.Prompts.Questions[0].ID != "q1" || !reflect.DeepEqual(s.Pending, PendingCounts(s.Prompts)) {
		t.Fatalf("prompts %+v", s.Prompts)
	}
	if len(s.Toasts) != 1 || s.Toasts[0].Text != "a needs an answer" {
		t.Fatalf("toasts %+v", s.Toasts)
	}
	if got := kinds(eff); !reflect.DeepEqual(got, []EffectKind{EffExpireToast}) {
		t.Fatalf("effects %v", got)
	}
}

func TestReduceEvent_question_replied(t *testing.T) {
	s := openState("a")
	s, _ = evApply(t, s, "question.asked", `{"id":"q1","session_id":"a","kind":"ask","items":[]}`)
	if s.Sessions["a"].Status != AgentWaitingAnswer {
		t.Fatalf("status %v", s.Sessions["a"].Status)
	}
	s, eff := evApply(t, s, "question.replied", `{"id":"q1","session_id":"a","dismissed":false,"answers":[["x"]]}`)
	if eff != nil || len(s.Prompts.Questions) != 0 || s.Sessions["a"].Status != AgentBusy {
		t.Fatalf("prompts %+v status %v effects %v", s.Prompts, s.Sessions["a"].Status, eff)
	}
}
