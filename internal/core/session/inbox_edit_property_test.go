package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: skills-mcp-context-composer-parity, Property 30: Editing a pending inbox item succeeds only while it is pending
//
// **Validates: Requirements 18.2, 18.5, 18.7**
func TestProperty30InboxTextEditPendingOnly(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		s, _, sid := inboxSession(t)
		it, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "original"})
		if err != nil {
			rt.Fatal(err)
		}
		status := rapid.SampledFrom([]string{InboxPending, InboxDelivered, InboxCancelled}).Draw(rt, "status")
		switch status {
		case InboxCancelled:
			if _, err := s.CancelInbox(ctx, it.ID); err != nil {
				rt.Fatal(err)
			}
		case InboxDelivered:
			m := Message{ID: NewMessageID(), SessionID: sid, Role: RoleUser}
			if err := s.DeliverInbox(ctx, it.ID, m, Part{}); err != nil {
				rt.Fatal(err)
			}
		}
		text := rapid.OneOf(
			rapid.StringMatching(`[ \t\n]{0,4}`),
			rapid.StringMatching(`[ \t]{0,2}[a-z]{1,8}[ \t]{0,2}`),
		).Draw(rt, "text")
		out, err := s.UpdateInboxText(ctx, it.ID, text)
		empty := strings.TrimSpace(text) == ""
		got, gerr := s.GetInbox(ctx, it.ID)
		if gerr != nil {
			rt.Fatal(gerr)
		}
		switch {
		case empty:
			if !errors.Is(err, ErrInvalid) || got.Text != "original" {
				rt.Fatalf("empty %q: err=%v text=%q", text, err, got.Text)
			}
		case status != InboxPending:
			if !errors.Is(err, ErrNotPending) || got.Text != "original" {
				rt.Fatalf("%s: err=%v text=%q", status, err, got.Text)
			}
		default:
			if err != nil || out.Text != text || got.Text != text {
				rt.Fatalf("pending %q: err=%v out=%q stored=%q", text, err, out.Text, got.Text)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 31: Moving a queued item swaps exactly one adjacent pair
//
// **Validates: Requirements 18.3, 18.6**
func TestProperty31InboxMoveSwapsOnePair(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		s, _, sid := inboxSession(t)
		n := rapid.IntRange(1, 8).Draw(rt, "n")
		ids := make([]string, n)
		for i := range ids {
			it, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "t"})
			if err != nil {
				rt.Fatal(err)
			}
			ids[i] = it.ID
		}
		// Cancel some so the pending seqs have gaps.
		var live []string
		for _, id := range ids {
			if rapid.Bool().Draw(rt, "cancel") && len(ids) > 1 {
				if _, err := s.CancelInbox(ctx, id); err != nil {
					rt.Fatal(err)
				}
				continue
			}
			live = append(live, id)
		}
		if len(live) == 0 {
			return
		}
		before, err := s.PendingInbox(ctx, sid)
		if err != nil {
			rt.Fatal(err)
		}
		idx := rapid.IntRange(0, len(before)-1).Draw(rt, "idx")
		dir := rapid.SampledFrom([]string{"up", "down"}).Draw(rt, "dir")
		if _, err := s.MoveInbox(ctx, sid, before[idx].ID, dir); err != nil {
			rt.Fatal(err)
		}
		after, err := s.PendingInbox(ctx, sid)
		if err != nil {
			rt.Fatal(err)
		}
		nb := idx - 1
		if dir == "down" {
			nb = idx + 1
		}
		wantSeq := map[string]int64{}
		for _, it := range before {
			wantSeq[it.ID] = it.Seq
		}
		if nb >= 0 && nb < len(before) {
			wantSeq[before[idx].ID], wantSeq[before[nb].ID] = before[nb].Seq, before[idx].Seq
		}
		if len(after) != len(before) {
			rt.Fatalf("len %d != %d", len(after), len(before))
		}
		prev := int64(0)
		for _, it := range after {
			if it.Seq != wantSeq[it.ID] || it.Seq <= prev {
				rt.Fatalf("item %s seq %d, want %d (before %+v after %+v)", it.ID, it.Seq, wantSeq[it.ID], before, after)
			}
			prev = it.Seq
		}
	})
}

func TestMoveInboxRejectsNonPendingAndForeignSession(t *testing.T) {
	ctx := context.Background()
	s, _, sid := inboxSession(t)
	a, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "a"})
	b, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "b"})
	if _, err := s.MoveInbox(ctx, "ses_other", a.ID, "down"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign session: %v", err)
	}
	if _, err := s.MoveInbox(ctx, sid, a.ID, "sideways"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad dir: %v", err)
	}
	if _, err := s.CancelInbox(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveInbox(ctx, sid, b.ID, "up"); !errors.Is(err, ErrNotPending) {
		t.Fatalf("cancelled: %v", err)
	}
	if got, err := s.MoveInbox(ctx, sid, a.ID, "down"); err != nil || got.Seq != a.Seq {
		t.Fatalf("end no-op: %+v %v", got, err)
	}
}
