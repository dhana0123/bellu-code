package timeline

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// roPart is a generated part: its id, type name and whether the type is unknown.
type roPart struct {
	id, typ string
	unknown bool
}

var roKnownTypes = []string{"text", "reasoning", "tool", "diff", "patch", "notice", "compaction"}
var roTools = []string{"read", "grep", "glob", "bash", "edit", "list"}

// roGen builds random messages with unique part ids and returns the expected
// flat part order.
func roGen(t *rapid.T) ([]*store.MessageState, []roPart) {
	nMsgs := rapid.IntRange(1, 6).Draw(t, "messages")
	var msgs []*store.MessageState
	var order []roPart
	for i := 0; i < nMsgs; i++ {
		role := rapid.SampledFrom([]string{"user", "assistant"}).Draw(t, "role")
		turn := rapid.SampledFrom([]string{"", "t1", "t2"}).Draw(t, "turn")
		m := &store.MessageState{}
		m.Meta.ID = fmt.Sprintf("m%d", i)
		m.Meta.Role = role
		m.Meta.TurnID = turn
		nParts := rapid.IntRange(0, 6).Draw(t, "parts")
		for j := 0; j < nParts; j++ {
			rp := roPart{id: fmt.Sprintf("m%dp%d", i, j)}
			if rapid.Bool().Draw(t, "unknown") {
				rp.unknown = true
				rp.typ = fmt.Sprintf("x_%s", rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "name"))
			} else {
				rp.typ = rapid.SampledFrom(roKnownTypes).Draw(t, "type")
			}
			data := json.RawMessage(`{"text":"hi"}`)
			if rp.typ == "tool" {
				b, _ := json.Marshal(map[string]string{
					"tool":   rapid.SampledFrom(roTools).Draw(t, "tool"),
					"status": rapid.SampledFrom([]string{"completed", "error", "running"}).Draw(t, "status"),
				})
				data = b
			}
			ps := part(rp.id, rp.typ, string(data))
			ps.Part.MessageID = m.Meta.ID
			m.Parts = append(m.Parts, ps)
			order = append(order, rp)
		}
		msgs = append(msgs, m)
	}
	return msgs, order
}

// Feature: bellu-code-tui, Property 10: Row order follows message and part order; unknown parts render generically
// **Validates: Requirements 4.2, 4.15**
func TestPropRowOrderAndUnknownParts(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		msgs, order := roGen(rt)
		if len(order) == 0 {
			return // all messages empty: only the empty-session row rules apply
		}
		grouping := rapid.SampledFrom([]Grouping{GroupNone, GroupAuto}).Draw(rt, "grouping")
		rows := BuildRows(msgs, RowOpts{Grouping: grouping})

		// Flatten the source parts of every row; this must equal the input order.
		var got []string
		generic := map[string]Row{}
		for _, r := range rows {
			if r.Kind == RowGeneric {
				if len(r.Parts) != 1 {
					rt.Fatalf("generic row has %d parts", len(r.Parts))
				}
				generic[r.Parts[0].ID] = r
			}
			for _, p := range r.Parts {
				got = append(got, p.ID)
			}
		}
		if len(got) != len(order) {
			rt.Fatalf("got %d parts in rows, want %d (%v)", len(got), len(order), got)
		}
		for i, p := range order {
			if got[i] != p.id {
				rt.Fatalf("position %d: got %s, want %s", i, got[i], p.id)
			}
		}
		if grouping == GroupNone && len(rows) != len(order) {
			rt.Fatalf("GroupNone: %d rows for %d parts", len(rows), len(order))
		}
		if len(rows) > len(order) {
			rt.Fatalf("more rows (%d) than parts (%d)", len(rows), len(order))
		}
		// Every unknown part has exactly one generic row carrying its type name.
		for _, p := range order {
			if !p.unknown {
				continue
			}
			r, ok := generic[p.id]
			if !ok {
				rt.Fatalf("unknown part %s has no generic row", p.id)
			}
			if r.TypeName != p.typ {
				rt.Fatalf("unknown part %s: TypeName %q, want %q", p.id, r.TypeName, p.typ)
			}
		}
	})
}
