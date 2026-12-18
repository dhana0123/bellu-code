package event

import (
	"encoding/json"
	"strings"
	"testing"
)

// Requirement 22.1: ephemeral events are written live without an id: line,
// in order with ring events, and a ring event after them is not dropped.
func TestSSEEphemeralHasNoID(t *testing.T) {
	bus := New()
	clock := newFakeClock()
	rec, stop := startStream(t, bus, clock)
	defer stop()

	a := bus.Publish(TypeMessagePartUpdate, json.RawMessage(`{"part":{}}`))
	bus.PublishEphemeral(TypeTextDelta, json.RawMessage(`{"delta":"hi"}`))
	b := bus.Publish(TypeSessionIdle, json.RawMessage(`{}`))

	waitFor(t, "three live messages", func() bool { return len(rec.messages()) >= 4 })
	msgs := rec.messages()[1:4]
	if !strings.Contains(msgs[0].text, "event: "+TypeMessagePartUpdate+"\n") ||
		!strings.HasPrefix(msgs[0].text, "id: ") {
		t.Fatalf("first: %q", msgs[0].text)
	}
	if msgs[1].text != "event: "+TypeTextDelta+"\ndata: {\"delta\":\"hi\"}\n\n" {
		t.Fatalf("delta: %q", msgs[1].text)
	}
	if !strings.HasPrefix(msgs[2].text, "id: ") || !strings.Contains(msgs[2].text, "event: "+TypeSessionIdle+"\n") {
		t.Fatalf("last: %q", msgs[2].text)
	}
	if b.ID != a.ID+1 {
		t.Fatalf("ids %d, %d", a.ID, b.ID)
	}
}
