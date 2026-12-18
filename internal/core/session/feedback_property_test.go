package session

import (
	"context"
	"testing"

	"pgregory.net/rapid"
)

// Feature: chat-timeline-parity, Property 12: Feedback store holds at most one value per message
//
// Validates: Requirements 12.12, 12.16
func TestFeedbackStoreOneValuePerMessageProperty(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		s, _, _ := newTestStore(t)
		ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
		if err != nil {
			rt.Fatal(err)
		}
		const n = 3
		ids := make([]string, n)
		for i := range ids {
			ids[i] = NewMessageID()
			if err := s.AppendMessage(ctx, Message{ID: ids[i], SessionID: ses.ID, Role: "assistant"}); err != nil {
				rt.Fatal(err)
			}
		}
		want := map[string]string{}
		ops := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) [2]int {
			return [2]int{rapid.IntRange(0, n-1).Draw(rt, "msg"), rapid.IntRange(0, 2).Draw(rt, "op")}
		}), 0, 30).Draw(rt, "ops")
		for _, o := range ops {
			id := ids[o[0]]
			switch o[1] {
			case 0, 1:
				v := []string{"good", "bad"}[o[1]]
				if _, err := s.SetMessageFeedback(ctx, ses.ID, id, v); err != nil {
					rt.Fatal(err)
				}
				want[id] = v
			default:
				if err := s.DeleteMessageFeedback(ctx, ses.ID, id); err != nil {
					rt.Fatal(err)
				}
				delete(want, id)
			}
		}
		list, err := s.ListMessageFeedback(ctx, ses.ID)
		if err != nil {
			rt.Fatal(err)
		}
		got := map[string]string{}
		for _, f := range list {
			if _, dup := got[f.MessageID]; dup {
				rt.Fatalf("more than one row for %s", f.MessageID)
			}
			got[f.MessageID] = f.Value
		}
		if len(got) != len(want) {
			rt.Fatalf("got %v want %v", got, want)
		}
		for id, v := range want {
			if got[id] != v {
				rt.Fatalf("message %s: got %q want %q", id, got[id], v)
			}
		}
	})
}
