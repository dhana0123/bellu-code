package timeline

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// grTools mixes exploration tools (any case) with other tools.
var grTools = []string{
	"read", "list", "glob", "grep", "webfetch", "websearch", "seek", "Read", "GREP",
	"bash", "edit", "question", "write",
}

var grStatuses = []string{"completed", "error", "running", "awaiting_permission"}

type grSrc struct {
	id      string
	explore bool
	pinned  bool
}

// grGen builds random messages and the expected runs of exploration parts.
// The expectation follows the documented behavior of BuildRows: exploration
// tools of mixed kinds merge, a run (even of one part) is one group, and a
// user message, a turn change, a message without a turn id or any other part
// ends the run. Failed, awaiting and open-call parts are pinned.
func grGen(t *rapid.T) ([]*store.MessageState, map[string]bool, [][]grSrc) {
	nMsgs := rapid.IntRange(1, 6).Draw(t, "messages")
	open := map[string]bool{}
	var msgs []*store.MessageState
	var runs [][]grSrc
	var cur []grSrc
	curTurn := ""
	flush := func() {
		if len(cur) > 0 {
			runs = append(runs, cur)
			cur = nil
		}
	}
	for i := 0; i < nMsgs; i++ {
		role := rapid.SampledFrom([]string{"user", "assistant", "assistant", "assistant"}).Draw(t, "role")
		turn := rapid.SampledFrom([]string{"", "t1", "t1", "t2"}).Draw(t, "turn")
		m := &store.MessageState{}
		m.Meta.ID = fmt.Sprintf("m%d", i)
		m.Meta.Role = role
		m.Meta.TurnID = turn
		if role == "user" || (len(cur) > 0 && (turn == "" || turn != curTurn)) {
			flush()
		}
		nParts := rapid.IntRange(0, 6).Draw(t, "parts")
		for j := 0; j < nParts; j++ {
			id := fmt.Sprintf("m%dp%d", i, j)
			var ps store.PartState
			if rapid.Bool().Draw(t, "isTool") {
				tool := rapid.SampledFrom(grTools).Draw(t, "tool")
				status := rapid.SampledFrom(grStatuses).Draw(t, "status")
				b, _ := json.Marshal(map[string]string{"tool": tool, "status": status})
				ps = part(id, "tool", string(b))
				ps.Part.CallID = "c-" + id
				isOpen := rapid.Bool().Draw(t, "open")
				if isOpen {
					open[ps.Part.CallID] = true
				}
				explore := ExplorationTools[strings.ToLower(tool)]
				if explore {
					if len(cur) == 0 {
						curTurn = turn
					}
					cur = append(cur, grSrc{id: id, explore: true,
						pinned: status == "error" || status == "awaiting_permission" || isOpen})
				} else {
					flush()
				}
			} else {
				typ := rapid.SampledFrom([]string{"text", "reasoning", "notice"}).Draw(t, "type")
				ps = part(id, typ, `{"text":"hi"}`)
				flush()
			}
			ps.Part.MessageID = m.Meta.ID
			m.Parts = append(m.Parts, ps)
		}
		msgs = append(msgs, m)
	}
	flush()
	return msgs, open, runs
}

func grIndex(msgs []*store.MessageState, id string) int {
	for i, m := range msgs {
		if m.Meta.ID == id {
			return i
		}
	}
	return 0
}

// Feature: bellu-code-tui, Property 26: Consecutive same-kind tool calls group correctly
// **Validates: Requirements 7.13**
func TestPropGroupMaximalRuns(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		msgs, open, runs := grGen(rt)
		total := 0
		for _, m := range msgs {
			total += len(m.Parts)
		}
		if total == 0 {
			return // no parts: only the empty-session row rules apply
		}

		// GroupAuto: exactly one tool_group per maximal run, in order.
		rows := BuildRows(msgs, RowOpts{Grouping: GroupAuto, OpenCallIDs: open})
		var groups []Row
		for _, r := range rows {
			switch r.Kind {
			case RowToolGroup:
				groups = append(groups, r)
			case RowTool:
				if ExplorationTools[strings.ToLower(r.Tool)] {
					rt.Fatalf("exploration tool %s left ungrouped (row %s)", r.Tool, r.ID)
				}
			}
		}
		if len(groups) != len(runs) {
			rt.Fatalf("got %d groups, want %d", len(groups), len(runs))
		}
		for i, g := range groups {
			want := runs[i]
			if len(g.Parts) != len(want) {
				rt.Fatalf("group %d: %d parts, want %d", i, len(g.Parts), len(want))
			}
			var wantPinned []string
			for k, p := range g.Parts {
				if p.ID != want[k].id {
					rt.Fatalf("group %d position %d: got %s, want %s", i, k, p.ID, want[k].id)
				}
				if want[k].pinned {
					wantPinned = append(wantPinned, p.ID)
				}
			}
			var gotPinned []string
			for _, p := range g.Pinned {
				gotPinned = append(gotPinned, p.ID)
			}
			if strings.Join(gotPinned, ",") != strings.Join(wantPinned, ",") {
				rt.Fatalf("group %d pinned %v, want %v", i, gotPinned, wantPinned)
			}
			// A group never spans a user message or a turn change.
			// Across messages the turn id must be set and equal; a user
			// message never joins a group that started earlier.
			first := g.Parts[0].MessageID
			for _, p := range g.Parts {
				if p.MessageID == first {
					continue
				}
				for _, m := range msgs {
					if m.Meta.ID != p.MessageID && m.Meta.ID != first {
						continue
					}
					if m.Meta.TurnID == "" || m.Meta.TurnID != msgs[grIndex(msgs, first)].Meta.TurnID {
						rt.Fatalf("group %d spans turns across messages %s and %s", i, first, p.MessageID)
					}
					if m.Meta.Role == "user" && m.Meta.ID != first {
						rt.Fatalf("group %d spans user message %s", i, m.Meta.ID)
					}
				}
			}
		}

		// GroupNone: no groups, one row per part, order preserved.
		none := BuildRows(msgs, RowOpts{Grouping: GroupNone, OpenCallIDs: open})
		if len(none) != total {
			rt.Fatalf("GroupNone: %d rows for %d parts", len(none), total)
		}
		for _, r := range none {
			if r.Kind == RowToolGroup {
				rt.Fatalf("GroupNone produced group %s", r.ID)
			}
		}
	})
}
