package agent_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-agent-parity, Property 27: Inbox delivers every item once
// Feature: bellu-agent-parity, Property 28: Prompts during a turn are always accepted
//
// **Validates: Requirements 17.1, 17.2, 17.3, 17.5, 17.6, 17.7, 1.6**
func TestParityProperty27And28InboxDelivery(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(0, 6).Draw(t, "prompts")
		turns := []fake.Turn{call("c1")}
		for i := 0; i < k+2; i++ {
			turns = append(turns, say(fmt.Sprintf("r%d", i)))
		}
		g := newGate()
		r, st, bus, sid := setupGate(tt, fake.New(turns...), g)
		ctx := context.Background()
		if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
			t.Fatal(err)
		}
		<-g.started
		type item struct {
			id, text, delivery string
			cancelled          bool
		}
		var items []item
		for i := 0; i < k; i++ {
			mode := rapid.SampledFrom([]string{"", session.DeliverySteer, session.DeliveryQueue}).Draw(t, "delivery")
			text := fmt.Sprintf("p%d", i)
			sub, err := r.Submit(ctx, ask(text), mode)
			if err != nil || sub.InboxID == "" || sub.TurnID != "" {
				t.Fatalf("prompt during turn: %+v %v", sub, err)
			}
			stored, err := st.GetInbox(ctx, sub.InboxID)
			want := mode
			if want == "" {
				want = session.DeliverySteer
			}
			if err != nil || stored.Delivery != want {
				t.Fatalf("stored delivery %q, want %q (%v)", stored.Delivery, want, err)
			}
			it := item{id: sub.InboxID, text: text, delivery: want}
			if rapid.IntRange(0, 3).Draw(t, "cancel") == 0 {
				if _, err := st.CancelInbox(ctx, sub.InboxID); err != nil {
					t.Fatal(err)
				}
				it.cancelled = true
			}
			items = append(items, it)
		}
		close(g.release)
		waitIdle(tt, r)
		texts, turnIDs := storedUsers(tt, st, sid)
		// The first turn takes "first", then every steer item at the step
		// boundary in order; each queued item then starts a turn of its own.
		want := []string{"first"}
		for _, it := range items {
			if !it.cancelled && it.delivery == session.DeliverySteer {
				want = append(want, it.text)
			}
		}
		steers := len(want)
		for _, it := range items {
			if !it.cancelled && it.delivery == session.DeliveryQueue {
				want = append(want, it.text)
			}
		}
		if !slices.Equal(texts, want) {
			t.Fatalf("delivered %q, want %q", texts, want)
		}
		for i := 1; i < len(turnIDs); i++ {
			same := turnIDs[i] == turnIDs[0]
			if i < steers && !same {
				t.Fatalf("steer item %q left the first turn", texts[i])
			}
			if i >= steers && (same || turnIDs[i] == turnIDs[i-1] && i > steers) {
				t.Fatalf("queued item %q did not start its own turn: %q", texts[i], turnIDs)
			}
		}
		if n := count(bus, event.TypeInboxDelivered); n != len(want) {
			t.Fatalf("inbox.delivered = %d, want %d", n, len(want))
		}
		if pending, _ := st.PendingInbox(ctx, sid); len(pending) != 0 {
			t.Fatalf("pending = %+v", pending)
		}
	})
}
