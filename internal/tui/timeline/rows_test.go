package timeline

import (
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func part(id, typ, data string) store.PartState {
	return store.PartState{Part: wire.Part{ID: id, Type: typ, Data: json.RawMessage(data)}}
}

func msg(id, role, turn string, parts ...store.PartState) *store.MessageState {
	return &store.MessageState{Meta: wire.Message{ID: id, Role: role, TurnID: turn}, Parts: parts}
}

func kinds(rows []Row) []RowKind {
	var k []RowKind
	for _, r := range rows {
		k = append(k, r.Kind)
	}
	return k
}

func TestEmptySession(t *testing.T) {
	rows := BuildRows(nil, RowOpts{})
	if len(rows) != 1 || rows[0].Kind != RowEmpty || rows[0].Text == "" {
		t.Fatalf("got %+v", rows)
	}
}

func TestKindsAndIDs(t *testing.T) {
	ms := []*store.MessageState{
		msg("m1", "user", "", part("p1", "text", `{"text":"hi"}`)),
		msg("m2", "assistant", "t1",
			part("p2", "reasoning", `{"text":"hm"}`),
			part("p3", "text", `{"text":"ok"}`),
			part("p4", "tool", `{"tool":"bash","status":"completed"}`),
			part("p5", "finish", `{"reason":"tool_calls"}`),
			part("p6", "weird", `{}`),
			part("p7", "diff", `{}`)),
	}
	ms[1].Meta.Error = json.RawMessage(`{"message":"boom"}`)
	rows := BuildRows(ms, RowOpts{})
	want := []RowKind{RowUser, RowReasoning, RowAssistantText, RowTool, RowGeneric, RowDiff, RowError}
	got := kinds(rows)
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if rows[0].ID != "m1/p1" || rows[4].TypeName != "weird" || rows[6].Text != "boom" {
		t.Fatalf("rows %+v", rows)
	}
}

func TestToolGroupAndVersions(t *testing.T) {
	read := `{"tool":"read","status":"completed"}`
	ms := []*store.MessageState{msg("m", "assistant", "t",
		part("a", "tool", read), part("h", "finish", `{"reason":"tool_calls"}`),
		part("b", "tool", `{"tool":"grep","status":"error"}`),
		part("c", "text", `{"text":"x"}`),
		part("d", "tool", read))}
	rows := BuildRows(ms, RowOpts{Grouping: GroupAuto})
	if got := kinds(rows); len(got) != 3 || got[0] != RowToolGroup || got[1] != RowAssistantText || got[2] != RowToolGroup {
		t.Fatalf("got %v", got)
	}
	if len(rows[0].Parts) != 2 || len(rows[0].Pinned) != 1 || rows[0].ID != "m/a" {
		t.Fatalf("group %+v", rows[0])
	}
	before := rows[0].Version
	ms[0].Parts[2].Version++
	if BuildRows(ms, RowOpts{Grouping: GroupAuto})[0].Version == before {
		t.Fatal("version unchanged")
	}
	if got := kinds(BuildRows(ms, RowOpts{})); got[0] != RowTool {
		t.Fatalf("no grouping: %v", got)
	}
}
