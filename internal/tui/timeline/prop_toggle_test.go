package timeline

import (
	"fmt"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// tgGen draws rows of mixed kinds, a random global state and random per-row
// overrides (some rows have none).
func tgGen(t *rapid.T) ([]Row, store.ExpandState) {
	kinds := []RowKind{RowReasoning, RowTool, RowToolGroup, RowAssistantText}
	n := rapid.IntRange(0, 12).Draw(t, "rows")
	st := DefaultExpand()
	st.Rows = map[string]bool{}
	st.Reasoning = rapid.Bool().Draw(t, "reasoning")
	st.Tools = rapid.Bool().Draw(t, "tools")
	st.Timestamps = rapid.Bool().Draw(t, "timestamps")
	var rows []Row
	for i := 0; i < n; i++ {
		r := Row{ID: fmt.Sprintf("r%d", i), Kind: rapid.SampledFrom(kinds).Draw(t, "kind")}
		rows = append(rows, r)
		if rapid.Bool().Draw(t, "override") {
			st.Rows[r.ID] = rapid.Bool().Draw(t, "value")
		}
	}
	return rows, st
}

func tgCheckKinds(rt *rapid.T, before, after store.ExpandState, rows []Row, match func(RowKind) bool) {
	n, anyCollapsed := 0, false
	for _, r := range rows {
		if match(r.Kind) {
			n++
			if !IsExpanded(before, r) {
				anyCollapsed = true
			}
		}
	}
	for _, r := range rows {
		if !match(r.Kind) {
			// Other kinds are untouched.
			if IsExpanded(after, r) != IsExpanded(before, r) {
				rt.Fatalf("row %s of another kind changed", r.ID)
			}
			continue
		}
		if _, ok := after.Rows[r.ID]; ok {
			rt.Fatalf("row %s kept its override", r.ID)
		}
		if n > 0 && IsExpanded(after, r) != anyCollapsed {
			rt.Fatalf("row %s expanded=%v, want %v (anyCollapsed)", r.ID, IsExpanded(after, r), anyCollapsed)
		}
	}
}

func TestTgDefaults(t *testing.T) {
	st := DefaultExpand()
	if st.Reasoning || st.Tools || st.Timestamps {
		t.Fatalf("defaults must be collapsed with timestamps hidden: %+v", st)
	}
}

// Feature: bellu-code-tui, Property 13: Visibility toggles are expand-all-or-collapse-all
// **Validates: Requirements 4.8, 4.9, 4.10**
func TestTgPropToggleTools(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		rows, st := tgGen(rt)
		orig := cloneExpand(st)
		after := ToggleTools(st, rows)
		tgCheckKinds(rt, orig, after, rows, func(k RowKind) bool { return k == RowTool || k == RowToolGroup })
		for k, v := range orig.Rows {
			if st.Rows[k] != v {
				rt.Fatal("input state was modified")
			}
		}
	})
}

// Feature: bellu-code-tui, Property 13: Visibility toggles are expand-all-or-collapse-all
// **Validates: Requirements 4.8, 4.9, 4.10**
func TestTgPropToggleReasoning(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		rows, st := tgGen(rt)
		after := ToggleReasoning(st, rows)
		tgCheckKinds(rt, st, after, rows, func(k RowKind) bool { return k == RowReasoning })
	})
}

// Feature: bellu-code-tui, Property 13: Visibility toggles are expand-all-or-collapse-all
// **Validates: Requirements 4.8, 4.9, 4.10**
func TestTgPropToggleTimestamps(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		_, st := tgGen(rt)
		after := ToggleTimestamps(st)
		if after.Timestamps == st.Timestamps {
			rt.Fatal("timestamps not flipped")
		}
		if ToggleTimestamps(after).Timestamps != st.Timestamps {
			rt.Fatal("double toggle is not identity")
		}
	})
}

// Feature: bellu-code-tui, Property 13: Visibility toggles are expand-all-or-collapse-all
// **Validates: Requirements 4.8, 4.9, 4.10, 20.19**
func TestTgPropToggleThinkingCycle(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		rows, st := tgGen(rt)
		st.Thinking = rapid.SampledFrom([]store.ThinkingMode{store.ThinkShown, store.ThinkCollapsed, store.ThinkHidden}).Draw(rt, "mode")
		st.Reasoning = st.Thinking == store.ThinkShown
		cur := st
		seen := map[store.ThinkingMode]bool{}
		for i := 0; i < 3; i++ {
			cur = ToggleThinking(cur, rows)
			seen[cur.Thinking] = true
			if cur.Reasoning != (cur.Thinking == store.ThinkShown) {
				rt.Fatalf("reasoning flag out of step with %v", cur.Thinking)
			}
		}
		if len(seen) != 3 {
			rt.Fatalf("cycle visited %d modes, want 3", len(seen))
		}
		if cur.Thinking != st.Thinking || cur.Reasoning != st.Reasoning {
			rt.Fatalf("three steps did not return to start: %v -> %v", st.Thinking, cur.Thinking)
		}
	})
}
