package agent_test

import (
	"context"
	"encoding/json"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-agent-parity, Property 34: Deltas add up to the part text
//
// **Validates: Requirements 22.1, 22.2, 22.4**
func TestParityProperty34DeltasAddUp(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		var parts []provider.Part
		for _, kind := range rapid.SliceOfN(rapid.IntRange(0, 1), 1, 12).Draw(t, "kinds") {
			text := rapid.StringMatching(`[a-zA-Z0-9 é\n]{1,8}`).Draw(t, "chunk")
			if kind == 0 {
				parts = append(parts, provider.TextDelta{Text: text})
			} else {
				parts = append(parts, provider.ReasoningDelta{Text: text})
			}
		}
		parts = append(parts, provider.Finish{Reason: provider.FinishStop})
		r, st, bus, sid := setup(tt, fake.New(fake.Turn{Parts: parts}))
		sub := bus.Subscribe()
		defer sub.Close()
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			t.Fatal(err)
		}
		evs := drain(tt, sub)
		waitIdle(tt, r)
		deltas, updated := map[string]string{}, map[string]bool{}
		for _, ev := range evs {
			switch ev.Type {
			case event.TypeTextDelta, event.TypeReasoningDelta:
				var d struct {
					PartID string `json:"part_id"`
					Delta  string `json:"delta"`
				}
				_ = json.Unmarshal(ev.Data, &d)
				deltas[d.PartID] += d.Delta
			case event.TypeMessagePartUpdate:
				var d struct {
					Part session.Part `json:"part"`
				}
				_ = json.Unmarshal(ev.Data, &d)
				updated[d.Part.ID] = true
			}
		}
		msgs, _ := st.Messages(context.Background(), sid)
		n := 0
		for _, m := range msgs {
			if m.Message.Role != session.RoleAssistant {
				continue
			}
			for _, part := range m.Parts {
				if part.Type != session.PartText && part.Type != session.PartReasoning {
					continue
				}
				n++
				var d struct{ Text string }
				_ = json.Unmarshal(part.Data, &d)
				if deltas[part.ID] != d.Text {
					t.Fatalf("part %s: deltas %q, text %q", part.ID, deltas[part.ID], d.Text)
				}
				if !updated[part.ID] {
					t.Fatalf("no message.part.updated for %s", part.ID)
				}
			}
		}
		if n != len(deltas) {
			t.Fatalf("stored %d parts, streamed %d", n, len(deltas))
		}
		for _, ev := range bus.Snapshot() {
			if ev.Type == event.TypeTextDelta || ev.Type == event.TypeReasoningDelta {
				t.Fatalf("%s in the replay ring", ev.Type)
			}
		}
	})
}
