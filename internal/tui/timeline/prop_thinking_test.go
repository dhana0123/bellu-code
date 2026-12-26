package timeline

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 57: Thinking_Mode cycles through three states
// **Validates: Requirements 20.19**
func TestTkPropThinkingExpandsPerMode(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		msgs, _ := roGen(rt)
		rows := BuildRows(msgs, RowOpts{})
		st := DefaultExpand()
		st.Thinking = rapid.SampledFrom([]store.ThinkingMode{
			store.ThinkShown, store.ThinkCollapsed, store.ThinkHidden,
		}).Draw(rt, "start")
		order := map[store.ThinkingMode]store.ThinkingMode{
			store.ThinkShown:     store.ThinkCollapsed,
			store.ThinkCollapsed: store.ThinkHidden,
			store.ThinkHidden:    store.ThinkShown,
		}
		for i := 0; i < 3; i++ {
			want := order[st.Thinking]
			st = ToggleThinking(st, rows)
			if st.Thinking != want {
				rt.Fatalf("step %d: got %v want %v", i, st.Thinking, want)
			}
			for _, r := range rows {
				if r.Kind != RowReasoning {
					continue
				}
				exp := IsExpanded(st, r)
				if st.Thinking == store.ThinkShown && !exp {
					rt.Fatalf("shown left reasoning row %s collapsed", r.ID)
				}
				if st.Thinking != store.ThinkShown && exp {
					rt.Fatalf("%v left reasoning row %s expanded", st.Thinking, r.ID)
				}
			}
		}
	})
}
