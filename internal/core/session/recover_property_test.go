package session

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Feature: bellu-agent-parity, Property 36: Recovery resumes orphaned turns within a budget
//
// Store side of recovery: taking over orphaned claims settles their open
// parts and counts the resume, a spent budget releases the claim, and a
// session with a fresh claim is left exactly as it was.
//
// **Validates: Requirements 25.1, 25.2, 25.3, 25.5**
func TestParityProperty36RecoveryWithinBudget(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		ctx := context.Background()
		s, _, _ := newTestStore(tt)
		now := time.UnixMilli(1_700_000_000_000)
		s.now = func() time.Time { return now }
		type sess struct {
			id      string
			fresh   bool
			resumes int
		}
		var all []sess
		n := rapid.IntRange(1, 5).Draw(t, "sessions")
		for i := 0; i < n; i++ {
			ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
			if err != nil {
				t.Fatal(err)
			}
			openTurn(tt, s, ses.ID)
			x := sess{id: ses.ID, fresh: rapid.Bool().Draw(t, "fresh"), resumes: rapid.IntRange(0, MaxResumes).Draw(t, "resumes")}
			// Stale claims beat long ago; fresh ones just now.
			s.now = func() time.Time { return now.Add(-2 * ClaimStale) }
			if x.fresh {
				s.now = func() time.Time { return now }
			}
			if err := s.ClaimSession(ctx, Claim{SessionID: x.id, Instance: "old", Resumes: x.resumes}); err != nil {
				t.Fatal(err)
			}
			all = append(all, x)
		}
		s.now = func() time.Time { return now }
		snapshot := map[string]string{}
		for _, x := range all {
			msgs, _ := s.Messages(ctx, x.id)
			b, _ := json.Marshal(msgs)
			snapshot[x.id] = string(b)
		}
		orphans, err := s.Orphans(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range orphans {
			_, err := s.TakeOver(ctx, o.SessionID, "new")
			if err != nil && !errors.Is(err, ErrResumeBudget) {
				t.Fatal(err)
			}
		}
		for _, x := range all {
			msgs, _ := s.Messages(ctx, x.id)
			c, held, _ := s.GetClaim(ctx, x.id)
			if x.fresh {
				b, _ := json.Marshal(msgs)
				if string(b) != snapshot[x.id] || !held || c.Instance != "old" || c.Resumes != x.resumes {
					t.Fatalf("fresh session %s changed (claim %+v %v)", x.id, c, held)
				}
				continue
			}
			for _, m := range msgs {
				for _, p := range m.Parts {
					var d struct{ Status string }
					_ = json.Unmarshal(p.Data, &d)
					if p.Type == PartTool && (d.Status == "pending" || d.Status == "running") {
						t.Fatalf("orphan %s: tool part %s still %s", x.id, p.ID, d.Status)
					}
				}
				if m.Message.Role == RoleAssistant && m.Message.Outcome == "" {
					t.Fatalf("orphan %s: message without outcome", x.id)
				}
			}
			if x.resumes < MaxResumes {
				if !held || c.Instance != "new" || c.Resumes != x.resumes+1 {
					t.Fatalf("orphan %s: claim %+v %v, want new with %d resumes", x.id, c, held, x.resumes+1)
				}
			} else if held {
				t.Fatalf("orphan %s at the budget kept its claim %+v", x.id, c)
			}
		}
	})
}

// openTurn stores an assistant message without outcome with a running and
// a pending tool part, as a killed process leaves it.
func openTurn(t *testing.T, s *Store, sid string) {
	t.Helper()
	ctx := context.Background()
	id := NewMessageID()
	if err := s.AppendMessage(ctx, Message{ID: id, SessionID: sid, Role: RoleAssistant, TurnID: "trn_1", ProviderID: "fake", ModelID: "m"}); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{"running", "pending", "completed"} {
		p := Part{ID: NewPartID(), MessageID: id, Type: PartTool, CallID: "c" + string(rune('1'+i)),
			Data: json.RawMessage(`{"tool":"shell","input":{},"status":"` + status + `"}`)}
		if err := s.UpsertPart(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
}
