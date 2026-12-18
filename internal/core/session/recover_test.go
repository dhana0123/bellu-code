package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// clockStore returns a store whose time is *now.
func clockStore(t *testing.T) (*Store, string, *time.Time) {
	t.Helper()
	s, _, _ := newTestStore(t)
	now := time.UnixMilli(1_700_000_000_000)
	s.now = func() time.Time { return now }
	ses, err := s.CreateSession(context.Background(), CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	return s, ses.ID, &now
}

func TestClaimLifecycle(t *testing.T) {
	ctx := context.Background()
	s, sid, now := clockStore(t)
	if err := s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "a"}); err != nil {
		t.Fatal(err)
	}
	if c, ok, _ := s.GetClaim(ctx, sid); !ok || c.Instance != "a" || c.Heartbeat != now.UnixMilli() {
		t.Fatalf("claim = %+v %v", c, ok)
	}
	if busy, _ := s.ClaimedElsewhere(ctx, sid, "a"); busy {
		t.Error("own claim counts as elsewhere")
	}
	if busy, _ := s.ClaimedElsewhere(ctx, sid, "b"); !busy {
		t.Error("fresh claim of a is not elsewhere for b")
	}
	if err := s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "b"}); !errors.Is(err, ErrClaimed) {
		t.Fatalf("second instance: %v", err)
	}
	if err := s.ClaimSession(ctx, Claim{SessionID: "ses_missing", Instance: "a"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown session: %v", err)
	}

	// The heartbeat keeps the claim fresh; without it the claim is orphaned
	// after ClaimStale.
	*now = now.Add(ClaimStale - time.Second)
	if err := s.BeatClaim(ctx, sid, "a"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(ClaimStale - time.Second)
	if o, _ := s.Orphans(ctx, *now); len(o) != 0 {
		t.Fatalf("renewed claim orphaned: %+v", o)
	}
	if err := s.BeatClaim(ctx, sid, "b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("beat of a foreign claim: %v", err)
	}
	*now = now.Add(time.Second)
	if o, _ := s.Orphans(ctx, *now); len(o) != 1 || o[0].SessionID != sid {
		t.Fatalf("orphans = %+v", o)
	}
	if busy, _ := s.ClaimedElsewhere(ctx, sid, "b"); busy {
		t.Error("stale claim counts as busy")
	}
	// A stale claim may be taken by another instance.
	if err := s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "b"}); err != nil {
		t.Fatal(err)
	}
	// Release removes only the own claim.
	if err := s.ReleaseClaim(ctx, sid, "a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GetClaim(ctx, sid); !ok {
		t.Fatal("release by a removed b's claim")
	}
	if err := s.ReleaseClaim(ctx, sid, "b"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GetClaim(ctx, sid); ok {
		t.Fatal("claim kept after release")
	}
	// Deleting the session removes its claim.
	_ = s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "a"})
	if err := s.DeleteSession(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GetClaim(ctx, sid); ok {
		t.Fatal("claim survived session delete")
	}
}

// staleTurn stores what a killed process leaves: an assistant message
// without outcome with a running tool, a pending subagent tool, a finished
// tool and a running compaction.
func staleTurn(t *testing.T, s *Store, sid string) (msgID string) {
	t.Helper()
	ctx := context.Background()
	msgID = NewMessageID()
	if err := s.AppendMessage(ctx, Message{ID: msgID, SessionID: sid, Role: RoleAssistant, TurnID: "trn_1",
		ProviderID: "fake", ModelID: "m"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Part{
		{ID: "prt_run", Type: PartTool, CallID: "c1", Data: json.RawMessage(`{"tool":"bash","input":{},"status":"running","time_start":5}`)},
		{ID: "prt_sub", Type: PartTool, CallID: "c2", Data: json.RawMessage(`{"tool":"task","input":{},"status":"pending","metadata":{"session_id":"ses_child"}}`)},
		{ID: "prt_done", Type: PartTool, CallID: "c3", Data: json.RawMessage(`{"tool":"read","input":{},"status":"completed","output":"x"}`)},
		{ID: "prt_cmp", Type: PartCompaction, Data: json.RawMessage(`{"status":"running"}`)},
	} {
		p.MessageID = msgID
		if err := s.UpsertPart(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	return msgID
}

func partData(t *testing.T, s *Store, sid, id string) map[string]any {
	t.Helper()
	msgs, err := s.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.ID == id {
				var d map[string]any
				if err := json.Unmarshal(p.Data, &d); err != nil {
					t.Fatal(err)
				}
				return d
			}
		}
	}
	t.Fatalf("part %s missing", id)
	return nil
}

func TestSettleStale(t *testing.T) {
	ctx := context.Background()
	s, sid, _ := clockStore(t)
	msgID := staleTurn(t, s, sid)
	got, err := s.SettleStale(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Settled{Tools: 2, Messages: 1, Compactions: 1}) {
		t.Fatalf("settled = %+v", got)
	}
	run := partData(t, s, sid, "prt_run")
	if run["status"] != "error" || run["error"] != "Interrupted: the server stopped while bash ran." || run["time_end"] == nil {
		t.Fatalf("running tool = %v", run)
	}
	sub := partData(t, s, sid, "prt_sub")
	if sub["status"] != "error" || !strings.Contains(sub["error"].(string), "ses_child") ||
		sub["metadata"].(map[string]any)["session_id"] != "ses_child" {
		t.Fatalf("subagent tool = %v", sub)
	}
	if d := partData(t, s, sid, "prt_done"); d["status"] != "completed" || d["error"] != nil {
		t.Fatalf("finished tool changed: %v", d)
	}
	if d := partData(t, s, sid, "prt_cmp"); d["status"] != "failed" {
		t.Fatalf("compaction = %v", d)
	}
	msgs, _ := s.Messages(ctx, sid)
	m := msgs[0].Message
	var e struct{ Kind string }
	_ = json.Unmarshal(m.Error, &e)
	if m.ID != msgID || m.Outcome != OutcomeAborted || e.Kind != KindInterrupted || m.TimeCompleted == nil {
		t.Fatalf("message = %+v %s", m, m.Error)
	}
	if again, _ := s.SettleStale(ctx, sid); again.Any() {
		t.Fatalf("second settle changed %+v", again)
	}
}

// A session with a fresh claim of another process is left unchanged by a
// turn start: no claim, no settling, no delivery.
func TestBeginTurnClaimedElsewhere(t *testing.T) {
	ctx := context.Background()
	s, sid, _ := clockStore(t)
	staleTurn(t, s, sid)
	if err := s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "other"}); err != nil {
		t.Fatal(err)
	}
	it, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "hi"})
	user := Message{ID: NewMessageID(), Role: RoleUser}
	text := Part{ID: NewPartID(), Data: json.RawMessage(`{"text":"hi"}`)}
	before, _ := s.Messages(ctx, sid)
	_, err := s.BeginTurn(ctx, sid, TurnStart{Claim: Claim{Instance: "me"}, ItemID: it.ID, User: user, Text: text})
	if !errors.Is(err, ErrClaimed) {
		t.Fatalf("err = %v", err)
	}
	after, _ := s.Messages(ctx, sid)
	if string(mustRaw(before)) != string(mustRaw(after)) {
		t.Fatal("rows changed")
	}
	if p, _ := s.PendingInbox(ctx, sid); len(p) != 1 {
		t.Fatalf("pending = %d", len(p))
	}
	// Once the claim is free the same start claims, settles and delivers.
	_ = s.ReleaseClaim(ctx, sid, "other")
	got, err := s.BeginTurn(ctx, sid, TurnStart{Claim: Claim{Instance: "me"}, ItemID: it.ID, User: user, Text: text})
	if err != nil || got.Tools != 2 || got.Messages != 1 {
		t.Fatalf("begin = %+v %v", got, err)
	}
	if c, ok, _ := s.GetClaim(ctx, sid); !ok || c.Instance != "me" || c.Resumes != 0 {
		t.Fatalf("claim = %+v", c)
	}
	if p, _ := s.PendingInbox(ctx, sid); len(p) != 0 {
		t.Fatal("item not delivered")
	}
}

func TestTakeOver(t *testing.T) {
	ctx := context.Background()
	s, sid, now := clockStore(t)
	staleTurn(t, s, sid)
	if _, err := s.TakeOver(ctx, sid, "new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no claim: %v", err)
	}
	_ = s.ClaimSession(ctx, Claim{SessionID: sid, Instance: "old", Resumes: MaxResumes - 1})
	if _, err := s.TakeOver(ctx, sid, "new"); !errors.Is(err, ErrClaimed) {
		t.Fatalf("fresh claim: %v", err)
	}
	if d := partData(t, s, sid, "prt_run"); d["status"] != "running" {
		t.Fatal("fresh claim settled")
	}
	*now = now.Add(ClaimStale)
	c, err := s.TakeOver(ctx, sid, "new")
	if err != nil || c.Instance != "new" || c.Resumes != MaxResumes || c.Heartbeat != now.UnixMilli() {
		t.Fatalf("take over = %+v %v", c, err)
	}
	if d := partData(t, s, sid, "prt_run"); d["status"] != "error" {
		t.Fatal("take over did not settle")
	}
	// The budget is spent: the claim goes away instead.
	*now = now.Add(ClaimStale)
	c, err = s.TakeOver(ctx, sid, "newer")
	if !errors.Is(err, ErrResumeBudget) || c.Resumes != MaxResumes || c.Instance != "new" {
		t.Fatalf("budget = %+v %v", c, err)
	}
	if _, ok, _ := s.GetClaim(ctx, sid); ok {
		t.Fatal("claim kept after the budget")
	}
}
