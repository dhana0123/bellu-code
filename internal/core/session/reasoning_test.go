package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Reasoning effort, notices and part secrets are stored, kept across a
// secret-less update, copied by fork and never encoded to JSON
// (Req 2.6, 5.6, 5.10, 10.12).
func TestReasoningTimelineColumns(t *testing.T) {
	ctx := context.Background()
	s, bus, _ := newTestStore(t)
	a, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})

	if e, err := s.LatestReasoningEffort(ctx, a.ID); err != nil || e != "" {
		t.Fatalf("empty latest = %q %v", e, err)
	}
	u1 := Message{ID: NewMessageID(), SessionID: a.ID, Role: RoleUser, ReasoningEffort: "high"}
	syn := Message{ID: NewMessageID(), SessionID: a.ID, Role: RoleUser, Synthetic: true, ReasoningEffort: "low",
		Notice: &Notice{Source: "subagent", State: OutcomeFailed, SessionID: "ses_kid"}}
	u2 := Message{ID: NewMessageID(), SessionID: a.ID, Role: RoleUser}
	as := Message{ID: NewMessageID(), SessionID: a.ID, Role: RoleAssistant, Outcome: OutcomeCompleted}
	for _, m := range []Message{u1, syn, u2, as} {
		if err := s.AppendMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if e, _ := s.LatestReasoningEffort(ctx, a.ID); e != "high" {
		t.Fatalf("latest = %q", e)
	}

	sig := "EqQBCkgI…ünïcode"
	p := Part{ID: NewPartID(), MessageID: as.ID, Type: PartReasoning, Data: json.RawMessage(`{"text":"hm"}`),
		Secret: &PartSecret{Signature: sig}}
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Secret, p.Data = nil, json.RawMessage(`{"text":"hmm"}`)
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertPart(ctx, Part{ID: NewPartID(), MessageID: as.ID, Type: PartNotice,
		Data: json.RawMessage(`{"kind":"reasoning_off","level":"info","text":"x"}`)}); err != nil {
		t.Fatal(err)
	}

	check := func(sid string) {
		t.Helper()
		msgs, err := s.Messages(ctx, sid)
		if err != nil || len(msgs) != 4 {
			t.Fatalf("messages %d %v", len(msgs), err)
		}
		if msgs[0].Message.ReasoningEffort != "high" || msgs[2].Message.ReasoningEffort != "" || msgs[2].Message.Notice != nil {
			t.Fatalf("effort: %+v", msgs)
		}
		if n := msgs[1].Message.Notice; n == nil || *n != *syn.Notice {
			t.Fatalf("notice = %+v", n)
		}
		parts := msgs[3].Parts
		if len(parts) != 2 || parts[0].Secret == nil || parts[0].Secret.Signature != sig ||
			string(parts[0].Data) != `{"text":"hmm"}` || parts[1].Secret != nil || parts[1].Type != PartNotice {
			t.Fatalf("parts = %+v", parts)
		}
		b, _ := json.Marshal(parts[0])
		if strings.Contains(string(b), "EqQBCkgI") {
			t.Fatalf("secret in JSON: %s", b)
		}
	}
	check(a.ID)
	for _, e := range bus.Snapshot() {
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), "EqQBCkgI") {
			t.Fatalf("secret in event: %s", b)
		}
	}

	f, err := s.ForkSession(ctx, a.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	check(f.ID)

	// An explicit empty secret clears the stored one.
	p.Secret = &PartSecret{}
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := s.Messages(ctx, a.ID); msgs[3].Parts[0].Secret != nil {
		t.Fatal("secret not cleared")
	}

	it, err := s.AddInbox(ctx, InboxItem{SessionID: a.ID, Text: "hi", ReasoningEffort: "medium",
		Notice: &Notice{Source: "shell", State: OutcomeCompleted}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetInbox(ctx, it.ID)
	if err != nil || got.ReasoningEffort != "medium" || got.Notice == nil || got.Notice.Source != "shell" {
		t.Fatalf("inbox = %+v %v", got, err)
	}
}
