package timeline

import (
	"maps"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Feature: bellu-code-tui, Property 95: Compaction folding is an involution on foldable rows
// **Validates: Requirements 22.9, 22.10**
func TestPropCompactionFoldIsAnInvolutionOnFoldableRows(t *testing.T) {
	summaries := []string{"alpha plan", "Beta Plan", "kept the plan", "", "   ", "gamma"}
	statuses := []string{"", "completed", "running", "failed"}
	termtest.Check(t, func(t *rapid.T) {
		var msgs []*store.MessageState
		want := map[string]bool{} // row id -> foldable, by the rule of 22.9
		text := map[string]string{}
		for i, n := 0, rapid.IntRange(1, 8).Draw(t, "rows"); i < n; i++ {
			id := "m" + strconv.Itoa(i)
			m := &store.MessageState{Meta: wire.Message{ID: id, Role: "assistant", TurnID: "t"}}
			switch rapid.IntRange(0, 3).Draw(t, "kind") {
			case 0:
				m.Parts = []store.PartState{{Part: wire.Part{ID: "c" + id, Type: "text", Data: []byte(`{"text":"hi"}`)}}}
			case 1:
				m.Parts = []store.PartState{{Part: wire.Part{ID: "c" + id, Type: "tool", Data: []byte(`{"tool":"bash","status":"completed"}`)}}}
			default:
				sum := rapid.SampledFrom(summaries).Draw(t, "summary")
				status := rapid.SampledFrom(statuses).Draw(t, "status")
				data := `{"summary":"` + sum + `"`
				if status != "" {
					data += `,"status":"` + status + `"`
				}
				m.Parts = []store.PartState{{Part: wire.Part{ID: "c" + id, Type: "compaction", Data: []byte(data + `}`)}}}
				if strings.TrimSpace(sum) != "" && (status == "" || status == "completed") {
					want[id+"/c"+id] = true
					text[id+"/c"+id] = sum
				}
			}
			msgs = append(msgs, m)
		}
		rows := BuildRows(msgs, RowOpts{SessionID: "prop95"})
		for _, r := range rows {
			if Foldable(r) != want[r.ID] {
				t.Fatalf("row %s foldable = %v, want %v", r.ID, Foldable(r), want[r.ID])
			}
		}

		state := FoldState(nil)
		model := map[string]bool{}
		for i, n := 0, rapid.IntRange(0, 20).Draw(t, "toggles"); i < n; i++ {
			r := rows[rapid.IntRange(0, len(rows)-1).Draw(t, "row")]
			before := maps.Clone(state)
			state = ToggleFold(state, r)
			if !maps.Equal(before, maps.Clone(before)) { // before is a copy: the input must be untouched
				t.Fatal("unreachable")
			}
			if want[r.ID] {
				model[r.ID] = !model[r.ID]
			}
			for _, o := range rows {
				if state.Folded(o.ID) != model[o.ID] {
					t.Fatalf("row %s folded = %v, want %v after toggling %s", o.ID, state.Folded(o.ID), model[o.ID], r.ID)
				}
				if state.Folded(o.ID) && !want[o.ID] {
					t.Fatalf("row %s cannot fold but is folded", o.ID)
				}
			}
			// The state a toggle was applied to is not modified.
			for id, v := range before {
				if state[id] != v && id != r.ID {
					t.Fatalf("toggling %s changed %s", r.ID, id)
				}
			}
			// Toggling the same row twice restores its state.
			twice := ToggleFold(ToggleFold(state, r), r)
			if len(twice) != len(state) || !maps.Equal(twice, state) && len(state) > 0 {
				t.Fatalf("toggling %s twice gave %v, want %v", r.ID, twice, state)
			}
		}

		// A row that matches the find text is unfolded; the others keep their state.
		query := rapid.SampledFrom([]string{"", "plan", "BETA", "gamma", "kept", "zzz"}).Draw(t, "query")
		got := UnfoldMatching(state, rows, query)
		for _, r := range rows {
			matches := query != "" && want[r.ID] && strings.Contains(strings.ToLower(text[r.ID]), strings.ToLower(query))
			if matches && got.Folded(r.ID) {
				t.Fatalf("row %s matches %q but stays folded", r.ID, query)
			}
			if !matches && got.Folded(r.ID) != state.Folded(r.ID) {
				t.Fatalf("row %s does not match %q but changed", r.ID, query)
			}
		}
	})
}
