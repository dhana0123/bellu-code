package wire

import (
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

func TestPartKeepsRawAndIgnoresUnknownFields(t *testing.T) {
	in := `{"id":"p1","message_id":"m1","session_id":"s1","ordinal":2,"type":"hologram","data":{"x":1},"time_created":1,"time_updated":2,"future":true}`
	var p Part
	if err := json.Unmarshal([]byte(in), &p); err != nil {
		t.Fatal(err)
	}
	if p.Type != "hologram" || p.Ordinal != 2 || !IsUnknownPartType(p.Type) {
		t.Fatalf("part = %+v", p)
	}
	if string(p.Raw) != in {
		t.Fatalf("Raw = %s", p.Raw)
	}
}

func TestMessageListAndToolPart(t *testing.T) {
	in := `{"data":[{"message":{"id":"m1","session_id":"s1","seq":1,"role":"assistant","time_created":1,"extra":1},` +
		`"parts":[{"id":"p1","message_id":"m1","session_id":"s1","ordinal":0,"type":"tool","data":{"tool":"read","status":"completed","input":{"a":1}},"time_created":1,"time_updated":1}]}]}`
	var l MessageList
	if err := json.Unmarshal([]byte(in), &l); err != nil {
		t.Fatal(err)
	}
	tp, ok := l.Data[0].Parts[0].Tool()
	if !ok || tp.Tool != "read" || tp.Status != "completed" {
		t.Fatalf("tool = %+v ok=%v", tp, ok)
	}
}

func TestPartTextAndDelta(t *testing.T) {
	p := Part{Type: PartText, Data: json.RawMessage(`{"text":"ab","k":1}`)}
	q := p.WithText("abc")
	if q.Text() != "abc" || p.Text() != "ab" {
		t.Fatalf("got %q, original %q", q.Text(), p.Text())
	}
	var d PartDeltaData
	if err := json.Unmarshal([]byte(`{"session_id":"s","message_id":"m","part_id":"p","delta":"x","more":1}`), &d); err != nil || d.PartID != "p" || d.Delta != "x" {
		t.Fatalf("delta = %+v err=%v", d, err)
	}
}

func TestEventTypeNamesExist(t *testing.T) {
	want := map[string]bool{}
	for _, n := range event.AllTypes {
		want[n] = true
	}
	for _, n := range []string{event.TypeTextDelta, event.TypeReasoningDelta, event.TypeMessagePartUpdate, event.TypeServerResync} {
		if !want[n] {
			t.Fatalf("event type %q missing", n)
		}
	}
}
