package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

func inboxSession(t *testing.T) (*Store, *event.Bus, string) {
	t.Helper()
	s, bus, _ := newTestStore(t)
	ses, err := s.CreateSession(context.Background(), CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	return s, bus, ses.ID
}

func eventItem(t *testing.T, e event.Event) InboxItem {
	t.Helper()
	var p struct {
		Item InboxItem `json:"item"`
	}
	if err := json.Unmarshal(e.Data, &p); err != nil {
		t.Fatal(err)
	}
	return p.Item
}

func lastEvents(bus *event.Bus, n int) []event.Event {
	all := bus.Snapshot()
	return all[len(all)-n:]
}

func TestAddInboxDefaultsAndOrder(t *testing.T) {
	ctx := context.Background()
	s, bus, sid := inboxSession(t)
	a, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Delivery != DeliverySteer || a.Kind != InboxPrompt || a.Status != InboxPending || a.Seq != 1 || a.ID == "" {
		t.Fatalf("defaults: %+v", a)
	}
	ev := lastEvents(bus, 1)[0]
	if ev.Type != event.TypeInboxAdded || !reflect.DeepEqual(eventItem(t, ev), a) {
		t.Fatalf("event %s %s", ev.Type, ev.Data)
	}
	b, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "second", Delivery: DeliveryQueue, Agent: "plan"})
	if err != nil || b.Seq != 2 || b.Delivery != DeliveryQueue {
		t.Fatalf("second = %+v %v", b, err)
	}
	c, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Kind: InboxCompact})
	if err != nil || c.Seq != 3 {
		t.Fatalf("compact = %+v %v", c, err)
	}
	got, err := s.PendingInbox(ctx, sid)
	if err != nil || len(got) != 3 || got[0].ID != a.ID || got[1].ID != b.ID || got[2].ID != c.ID {
		t.Fatalf("pending = %+v %v", got, err)
	}
	if got[1].Agent != "plan" || got[1].Text != "second" {
		t.Fatalf("stored fields: %+v", got[1])
	}

	if _, err := s.AddInbox(ctx, InboxItem{SessionID: "ses_nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown session err = %v", err)
	}
	if _, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Delivery: "later"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad delivery err = %v", err)
	}
	if _, err := s.AddInbox(ctx, InboxItem{SessionID: sid, Kind: "move"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad kind err = %v", err)
	}
	if _, err := s.PendingInbox(ctx, "ses_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("pending unknown session err = %v", err)
	}
	other, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if got, err := s.PendingInbox(ctx, other.ID); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty pending = %#v %v", got, err)
	}
}

func TestSetDeliveryAndCancel(t *testing.T) {
	ctx := context.Background()
	s, bus, sid := inboxSession(t)
	it, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "x"})

	n := len(bus.Snapshot())
	same, err := s.SetDelivery(ctx, it.ID, DeliverySteer)
	if err != nil || same.Delivery != DeliverySteer || len(bus.Snapshot()) != n {
		t.Fatalf("unchanged switch = %+v %v, events %d -> %d", same, err, n, len(bus.Snapshot()))
	}
	q, err := s.SetDelivery(ctx, it.ID, DeliveryQueue)
	if err != nil || q.Delivery != DeliveryQueue {
		t.Fatalf("switch = %+v %v", q, err)
	}
	if ev := lastEvents(bus, 1)[0]; ev.Type != event.TypeInboxChanged || eventItem(t, ev).Delivery != DeliveryQueue {
		t.Fatalf("changed event %s %s", ev.Type, ev.Data)
	}
	if _, err := s.SetDelivery(ctx, it.ID, "soon"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad delivery err = %v", err)
	}
	if _, err := s.SetDelivery(ctx, "inb_nope", DeliveryQueue); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown item err = %v", err)
	}

	c, err := s.CancelInbox(ctx, it.ID)
	if err != nil || c.Status != InboxCancelled {
		t.Fatalf("cancel = %+v %v", c, err)
	}
	if ev := lastEvents(bus, 1)[0]; ev.Type != event.TypeInboxRemoved || eventItem(t, ev).ID != it.ID {
		t.Fatalf("removed event %s %s", ev.Type, ev.Data)
	}
	if got, _ := s.PendingInbox(ctx, sid); len(got) != 0 {
		t.Fatalf("cancelled item still pending: %+v", got)
	}
	// A cancelled item cannot change, be cancelled again, or be delivered.
	if _, err := s.CancelInbox(ctx, it.ID); !errors.Is(err, ErrNotPending) {
		t.Errorf("second cancel err = %v", err)
	}
	if _, err := s.SetDelivery(ctx, it.ID, DeliverySteer); !errors.Is(err, ErrNotPending) {
		t.Errorf("switch cancelled err = %v", err)
	}
	m := Message{ID: NewMessageID(), Role: RoleUser}
	if err := s.DeliverInbox(ctx, it.ID, m, Part{}); !errors.Is(err, ErrNotPending) {
		t.Errorf("deliver cancelled err = %v", err)
	}
	if msgs, _ := s.Messages(ctx, sid); len(msgs) != 0 {
		t.Fatalf("cancelled item produced a message: %+v", msgs)
	}
	if _, err := s.CancelInbox(ctx, "inb_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("cancel unknown err = %v", err)
	}
}

func TestDeliverInboxOnce(t *testing.T) {
	ctx := context.Background()
	s, bus, sid := inboxSession(t)
	it, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "steer me"})
	other, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "later", Delivery: DeliveryQueue})

	m := Message{ID: NewMessageID(), Role: RoleUser, Agent: "build", Synthetic: true}
	p := Part{ID: NewPartID(), Type: PartText, Data: json.RawMessage(`{"text":"steer me"}`)}
	if err := s.DeliverInbox(ctx, it.ID, m, p); err != nil {
		t.Fatal(err)
	}
	evs := lastEvents(bus, 3)
	if evs[0].Type != event.TypeMessageUpdated || evs[1].Type != event.TypeMessagePartUpdate || evs[2].Type != event.TypeInboxDelivered {
		t.Fatalf("events = %v", []string{evs[0].Type, evs[1].Type, evs[2].Type})
	}
	if d := eventItem(t, evs[2]); d.Status != InboxDelivered || d.MessageID != m.ID {
		t.Fatalf("delivered item = %+v", d)
	}
	msgs, err := s.Messages(ctx, sid)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %+v %v", msgs, err)
	}
	got := msgs[0]
	if got.Message.ID != m.ID || got.Message.SessionID != sid || got.Message.Seq != 1 || !got.Message.Synthetic {
		t.Fatalf("message = %+v", got.Message)
	}
	if len(got.Parts) != 1 || got.Parts[0].ID != p.ID || string(got.Parts[0].Data) != `{"text":"steer me"}` {
		t.Fatalf("parts = %+v", got.Parts)
	}
	if pend, _ := s.PendingInbox(ctx, sid); len(pend) != 1 || pend[0].ID != other.ID {
		t.Fatalf("pending after deliver = %+v", pend)
	}

	// The same item never becomes a second message.
	n := len(bus.Snapshot())
	m2 := Message{ID: NewMessageID(), Role: RoleUser}
	if err := s.DeliverInbox(ctx, it.ID, m2, Part{}); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second deliver err = %v", err)
	}
	if msgs, _ := s.Messages(ctx, sid); len(msgs) != 1 || len(bus.Snapshot()) != n {
		t.Fatalf("second deliver stored or published: %d messages", len(msgs))
	}

	// A compaction request has no text part; a non-user message is refused.
	if err := s.DeliverInbox(ctx, other.ID, Message{ID: NewMessageID(), Role: RoleAssistant}, Part{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("assistant message err = %v", err)
	}
	if err := s.DeliverInbox(ctx, other.ID, Message{ID: NewMessageID(), Role: RoleUser}, Part{}); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := s.Messages(ctx, sid); len(msgs) != 2 || msgs[1].Message.Seq != 2 || len(msgs[1].Parts) != 0 || msgs[1].Message.Synthetic {
		t.Fatalf("second message = %+v", msgs)
	}
}

func TestDeliverInboxRejectsOtherSession(t *testing.T) {
	ctx := context.Background()
	s, _, sid := inboxSession(t)
	b, _ := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	it, _ := s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "x"})
	m := Message{ID: NewMessageID(), SessionID: b.ID, Role: RoleUser}
	if err := s.DeliverInbox(ctx, it.ID, m, Part{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-session err = %v", err)
	}
	if pend, _ := s.PendingInbox(ctx, sid); len(pend) != 1 {
		t.Fatalf("item must stay pending: %+v", pend)
	}
}

func TestInboxCascadesWithSession(t *testing.T) {
	ctx := context.Background()
	s, _, sid := inboxSession(t)
	_, _ = s.AddInbox(ctx, InboxItem{SessionID: sid, Text: "x"})
	if err := s.DeleteSession(ctx, sid); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM session_inbox`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("inbox rows after delete = %d %v", n, err)
	}
}
