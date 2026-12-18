package agent_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// drain reads the subscription until session.idle.
func drain(t *testing.T, sub *event.Subscription) []event.Event {
	t.Helper()
	var out []event.Event
	for ev := range sub.C {
		out = append(out, ev)
		if ev.Type == event.TypeSessionIdle {
			return out
		}
	}
	t.Fatal("subscription closed before session.idle")
	return nil
}

// Requirements 22.1, 22.3, 22.4: each streamed increment is a live delta of
// its part, the steps are announced with usage, and message.part.updated
// still carries every part.
func TestStepAndDeltaEvents(t *testing.T) {
	ctx := context.Background()
	p := fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ReasoningDelta{Text: "th"}, provider.ReasoningDelta{Text: "ink"},
			provider.TextDelta{Text: "he"}, provider.TextDelta{Text: "llo"},
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 10, OutputTokens: 4, CacheReadTokens: 3, CacheWriteTokens: 2},
		}},
		say("done"),
	)
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	evs := drain(t, sub)
	waitIdle(t, r)

	deltas := map[string]string{} // part id -> concatenated deltas
	kinds := map[string]string{}  // part id -> event type
	updated := map[string]bool{}  // parts seen in message.part.updated
	var started, ended []map[string]any
	for _, ev := range evs {
		switch ev.Type {
		case event.TypeTextDelta, event.TypeReasoningDelta:
			if ev.ID != 0 {
				t.Fatalf("%s has id %d", ev.Type, ev.ID)
			}
			var d struct {
				SessionID string `json:"session_id"`
				MessageID string `json:"message_id"`
				PartID    string `json:"part_id"`
				Delta     string `json:"delta"`
			}
			if err := json.Unmarshal(ev.Data, &d); err != nil {
				t.Fatal(err)
			}
			if d.SessionID != sid || d.MessageID == "" {
				t.Fatalf("delta = %+v", d)
			}
			if !updated[d.PartID] {
				t.Fatalf("delta for part %s before its message.part.updated", d.PartID)
			}
			deltas[d.PartID] += d.Delta
			kinds[d.PartID] = ev.Type
		case event.TypeMessagePartUpdate:
			var d struct {
				Part session.Part `json:"part"`
			}
			if err := json.Unmarshal(ev.Data, &d); err != nil {
				t.Fatal(err)
			}
			updated[d.Part.ID] = true
		case event.TypeStepStarted, event.TypeStepEnded:
			var m map[string]any
			if err := json.Unmarshal(ev.Data, &m); err != nil {
				t.Fatal(err)
			}
			if ev.Type == event.TypeStepStarted {
				started = append(started, m)
			} else {
				ended = append(ended, m)
			}
		}
	}

	// The deltas of each part add up to its stored text.
	msgs, err := st.Messages(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	stored := 0
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type != session.PartText && part.Type != session.PartReasoning {
				continue
			}
			if m.Message.Role != session.RoleAssistant {
				continue
			}
			stored++
			var d struct{ Text string }
			_ = json.Unmarshal(part.Data, &d)
			if deltas[part.ID] != d.Text {
				t.Fatalf("part %s: deltas %q, text %q", part.ID, deltas[part.ID], d.Text)
			}
			want := event.TypeTextDelta
			if part.Type == session.PartReasoning {
				want = event.TypeReasoningDelta
			}
			if kinds[part.ID] != want {
				t.Fatalf("part %s (%s) streamed as %s", part.ID, part.Type, kinds[part.ID])
			}
		}
	}
	if stored != 3 || len(deltas) != 3 {
		t.Fatalf("stored parts %d, streamed parts %d", stored, len(deltas))
	}

	// Two steps, numbered from 1, each started and ended once with usage.
	if len(started) != 2 || len(ended) != 2 {
		t.Fatalf("step.started %d, step.ended %d", len(started), len(ended))
	}
	for i := range started {
		if started[i]["step"] != float64(i+1) || ended[i]["step"] != float64(i+1) ||
			started[i]["message_id"] != ended[i]["message_id"] || started[i]["session_id"] != sid {
			t.Fatalf("step %d: started %v, ended %v", i+1, started[i], ended[i])
		}
	}
	e := ended[0]
	if e["finish_reason"] != "tool_calls" || e["tokens_input"] != float64(10) || e["tokens_output"] != float64(4) ||
		e["tokens_cache_read"] != float64(3) || e["tokens_cache_write"] != float64(2) {
		t.Fatalf("step.ended = %v", e)
	}

	// Deltas never reach the replay ring; the durable events do.
	for _, ev := range bus.Snapshot() {
		if ev.Type == event.TypeTextDelta || ev.Type == event.TypeReasoningDelta {
			t.Fatalf("%s in the ring", ev.Type)
		}
	}
	if n := count(bus, event.TypeStepEnded); n != 2 {
		t.Fatalf("step.ended in ring = %d", n)
	}
}

// toolInput is what the tool.input.* events said about one call.
type toolInput struct {
	partID, tool, deltas string
	started, ended       int
	partBefore           bool // message.part.updated for the part came before started
	partAtEnd            bool // message.part.updated for the part came before ended
}

// collectToolInput checks the common shape of tool.input.* events and groups
// them by call id.
func collectToolInput(t *testing.T, sid string, evs []event.Event) map[string]*toolInput {
	t.Helper()
	calls := map[string]*toolInput{}
	seenPart := map[string]bool{}
	get := func(id string) *toolInput {
		if calls[id] == nil {
			calls[id] = &toolInput{}
		}
		return calls[id]
	}
	for _, ev := range evs {
		var d struct {
			SessionID string `json:"session_id"`
			MessageID string `json:"message_id"`
			PartID    string `json:"part_id"`
			CallID    string `json:"call_id"`
			Tool      string `json:"tool"`
			Delta     string `json:"delta"`
		}
		switch ev.Type {
		case event.TypeMessagePartUpdate:
			var p struct {
				Part session.Part `json:"part"`
			}
			if err := json.Unmarshal(ev.Data, &p); err != nil {
				t.Fatal(err)
			}
			seenPart[p.Part.ID] = true
			continue
		case event.TypeToolInputStarted, event.TypeToolInputDelta, event.TypeToolInputEnded:
		default:
			continue
		}
		if err := json.Unmarshal(ev.Data, &d); err != nil {
			t.Fatal(err)
		}
		if d.SessionID != sid || d.MessageID == "" || d.PartID == "" {
			t.Fatalf("%s = %s", ev.Type, ev.Data)
		}
		c := get(d.CallID)
		if c.partID != "" && c.partID != d.PartID {
			t.Fatalf("%s: part id %s, earlier %s", ev.Type, d.PartID, c.partID)
		}
		c.partID = d.PartID
		switch ev.Type {
		case event.TypeToolInputStarted:
			if ev.ID == 0 {
				t.Fatal("tool.input.started is not in the ring")
			}
			c.started++
			c.tool = d.Tool
			c.partBefore = seenPart[d.PartID]
		case event.TypeToolInputDelta:
			if ev.ID != 0 {
				t.Fatalf("tool.input.delta has id %d", ev.ID)
			}
			if c.started == 0 || c.ended > 0 {
				t.Fatal("tool.input.delta outside started/ended")
			}
			c.deltas += d.Delta
		case event.TypeToolInputEnded:
			if ev.ID == 0 {
				t.Fatal("tool.input.ended is not in the ring")
			}
			c.ended++
			c.partAtEnd = seenPart[d.PartID]
		}
	}
	return calls
}

// toolPartIDs maps call id to the id of the stored tool part.
func toolPartIDs(t *testing.T, st *session.Store, sid string) map[string]string {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type != session.PartTool {
				continue
			}
			out[p.CallID] = p.ID
		}
	}
	return out
}

// Requirement 22.2: streamed tool input is published as started, live deltas
// and ended, under the id of the tool part created at the complete call; a
// call that arrives complete gets a synthesized start and end.
func TestToolInputEvents(t *testing.T) {
	ctx := context.Background()
	p := fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ToolInputStart{ID: "c1", Name: "read"},
			provider.ToolInputDelta{ID: "c1", Text: `{"pa`},
			provider.ToolInputDelta{ID: "c1", Text: `th":"a"}`},
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{"path":"a"}`)},
			provider.ToolCall{ID: "c2", Name: "read", Arguments: []byte(`{}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		say("done"),
	)
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	evs := drain(t, sub)
	waitIdle(t, r)

	calls := collectToolInput(t, sid, evs)
	parts := toolPartIDs(t, st, sid)
	if len(calls) != 2 {
		t.Fatalf("calls = %v", calls)
	}
	c1, c2 := calls["c1"], calls["c2"]
	if c1 == nil || c1.started != 1 || c1.ended != 1 || c1.tool != "read" || c1.deltas != `{"path":"a"}` ||
		c1.partBefore || !c1.partAtEnd || c1.partID != parts["c1"] {
		t.Fatalf("c1 = %+v, part %s", c1, parts["c1"])
	}
	if c2 == nil || c2.started != 1 || c2.ended != 1 || c2.tool != "read" || c2.deltas != "" ||
		!c2.partAtEnd || c2.partID != parts["c2"] {
		t.Fatalf("c2 = %+v, part %s", c2, parts["c2"])
	}
	for _, ev := range bus.Snapshot() {
		if ev.Type == event.TypeToolInputDelta {
			t.Fatal("tool.input.delta in the ring")
		}
	}
}

// Requirement 22.2: an input whose call never completes still ends with the
// step, and no tool part is created for it.
func TestToolInputEndsWhenCallNeverCompletes(t *testing.T) {
	ctx := context.Background()
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolInputStart{ID: "c1", Name: "read"},
		provider.ToolInputDelta{ID: "c1", Text: `{"pa`},
		provider.TextDelta{Text: "never mind"},
		provider.Finish{Reason: provider.FinishStop},
	}})
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	evs := drain(t, sub)
	waitIdle(t, r)

	c := collectToolInput(t, sid, evs)["c1"]
	if c == nil || c.started != 1 || c.ended != 1 || c.deltas != `{"pa` || c.partAtEnd {
		t.Fatalf("c1 = %+v", c)
	}
	if ids := toolPartIDs(t, st, sid); len(ids) != 0 {
		t.Fatalf("tool parts = %v", ids)
	}
}

// A reasoning part records time_start when it opens and time_end when its
// block closes, so clients can show it as finished.
func TestReasoningPartTimes(t *testing.T) {
	ctx := context.Background()
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ReasoningDelta{Text: "th"}, provider.ReasoningDelta{Text: "ink"},
		provider.TextDelta{Text: "hi"},
		provider.Finish{Reason: provider.FinishStop},
	}})
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	drain(t, sub)
	waitIdle(t, r)
	msgs, err := st.Messages(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type != session.PartReasoning {
				continue
			}
			found = true
			var d struct {
				Text  string `json:"text"`
				Start *int64 `json:"time_start"`
				End   *int64 `json:"time_end"`
			}
			if err := json.Unmarshal(part.Data, &d); err != nil {
				t.Fatal(err)
			}
			if d.Text != "think" || d.Start == nil || d.End == nil || *d.Start <= 0 || *d.End < *d.Start {
				t.Fatalf("reasoning data = %s", part.Data)
			}
		}
	}
	if !found {
		t.Fatal("no reasoning part stored")
	}
}
