package agent

import (
	"fmt"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-agent-parity, Property 31: Instruction updates
//
// **Validates: Requirements 19.3, 19.4**
func TestParityProperty31InstructionUpdates(t *testing.T) {
	keys := []string{"file:/w/AGENTS.md", "file:/w/a.md", "file:/w/b.md", EntryEnvironment, EntryDate}
	draw := func(t *rapid.T) []InstructionEntry {
		var out []InstructionEntry
		for _, k := range keys {
			if rapid.Bool().Draw(t, "present") {
				out = append(out, InstructionEntry{Key: k, Value: fmt.Sprintf("v%d", rapid.IntRange(0, 2).Draw(t, "value"))})
			}
		}
		return out
	}
	hash := func(es []InstructionEntry) []session.InstructionHash {
		var vals []session.InstructionValue
		for _, e := range es {
			vals = append(vals, session.InstructionValue{Key: e.Key, Value: e.Value})
		}
		return session.HashInstructions(vals)
	}
	rapid.Check(t, func(t *rapid.T) {
		cur := draw(t)
		state := session.InstructionState{Current: hash(cur)}
		for step := 0; step < rapid.IntRange(1, 6).Draw(t, "steps"); step++ {
			next := draw(t)
			deltas := Observe(next, state)
			old := map[string]string{}
			for _, e := range cur {
				old[e.Key] = e.Value
			}
			now := map[string]string{}
			for _, e := range next {
				now[e.Key] = e.Value
			}
			var want []InstructionDelta
			for _, e := range next {
				if v, ok := old[e.Key]; !ok || v != e.Value {
					want = append(want, InstructionDelta{Key: e.Key, Value: e.Value})
				}
			}
			for _, h := range state.Current {
				if _, ok := now[h.Key]; !ok {
					want = append(want, InstructionDelta{Key: h.Key, Removed: true})
				}
			}
			// An unchanged (key, value) set gives no update at all.
			if len(want) == 0 && deltas != nil {
				t.Fatalf("update for an unchanged set: %+v", deltas)
			}
			if !slices.Equal(deltas, want) {
				t.Fatalf("deltas %+v, want %+v (from %+v to %+v)", deltas, want, cur, next)
			}
			state.Current = hash(next)
			cur = next
		}
	})
}
