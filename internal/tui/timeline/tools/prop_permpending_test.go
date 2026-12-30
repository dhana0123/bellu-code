package tools

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// ppHolds is an independent reading of "the input holds the target": some
// string value of the decoded input equals or contains it.
func ppHolds(v any, target string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, target)
	case []any:
		for _, e := range x {
			if ppHolds(e, target) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if ppHolds(e, target) {
				return true
			}
		}
	}
	return false
}

func ppInputHolds(t *rapid.T, p wire.Part, target string) bool {
	var d struct {
		Input any `json:"input"`
	}
	if err := json.Unmarshal(p.Data, &d); err != nil {
		t.Fatalf("part data: %v", err)
	}
	if s, ok := d.Input.(string); ok { // input kept as encoded text while it streams
		var in any
		if json.Unmarshal([]byte(s), &in) != nil {
			return strings.Contains(s, target)
		}
		return ppHolds(in, target)
	}
	return ppHolds(d.Input, target)
}

// Feature: bellu-code-tui, Property 91: A pending permission marks at most one running tool row
// **Validates: Requirements 22.37, 22.38**
func TestPropPermissionMarksRunningSameSessionPartsOnce(t *testing.T) {
	toolNames := []string{"shell", "edit", "read"}
	targets := []string{"ls", "go test", "a.go", "dir/b.go"}
	sessions := []string{"s1", "s2"}
	statuses := []string{"pending", "running", "running", "completed", "error"}
	termtest.Check(t, func(t *rapid.T) {
		var parts []wire.Part
		for i, n := 0, rapid.IntRange(0, 8).Draw(t, "parts"); i < n; i++ {
			in := map[string]any{}
			switch rapid.IntRange(0, 2).Draw(t, "shape") {
			case 0:
				in["command"] = "run " + rapid.SampledFrom(targets).Draw(t, "value")
			case 1:
				in["nested"] = map[string]any{"list": []any{rapid.SampledFrom(targets).Draw(t, "value")}}
			default:
				in["note"] = "none"
			}
			p := toolPart("p"+strconv.Itoa(i), rapid.SampledFrom(toolNames).Draw(t, "tool"), rapid.SampledFrom(statuses).Draw(t, "status"), in, nil)
			p.SessionID = rapid.SampledFrom(sessions).Draw(t, "session")
			parts = append(parts, p)
		}
		var reqs []wire.PermissionRequest
		for i, n := 0, rapid.IntRange(0, 6).Draw(t, "requests"); i < n; i++ {
			reqs = append(reqs, wire.PermissionRequest{
				ID: "r" + strconv.Itoa(i), SessionID: "s1",
				Tool: rapid.SampledFrom(toolNames).Draw(t, "rtool"), Target: rapid.SampledFrom(targets).Draw(t, "rtarget"),
			})
		}
		got := PendingTool(reqs, parts)
		if len(got) != len(reqs) {
			t.Fatalf("%d results for %d requests", len(got), len(reqs))
		}
		marked := map[int]bool{}
		for i, idx := range got {
			if idx < 0 {
				continue
			}
			if idx >= len(parts) || marked[idx] {
				t.Fatalf("request %d marks part %d (twice or out of range): %v", i, idx, got)
			}
			marked[idx] = true
			v, _ := ViewOf(parts[idx])
			if v.Status != "running" || v.Tool != reqs[i].Tool || parts[idx].SessionID != reqs[i].SessionID || !ppInputHolds(t, parts[idx], reqs[i].Target) {
				t.Fatalf("request %+v marks part %d that does not match: %+v", reqs[i], idx, v)
			}
		}

		// Through the Timeline: exactly the marked parts show as pending, and
		// none once the requests are replied.
		msg := &store.MessageState{Meta: wire.Message{ID: "m1", SessionID: "s1", Role: "assistant"}}
		for _, p := range parts {
			p.MessageID = "m1"
			msg.Parts = append(msg.Parts, store.PartState{Part: p})
		}
		st := store.NewState()
		st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
		st.Prompts.Permissions = reqs
		t.Cleanup(func() { setPending("s1", nil) })
		timeline.BuildRows([]*store.MessageState{msg}, timeline.RowOpts{SessionID: "s1", State: &st})
		for i, p := range parts {
			if PermissionPending(p.ID) != marked[i] {
				t.Fatalf("part %d pending=%v, marked=%v", i, PermissionPending(p.ID), marked[i])
			}
		}
		st.Prompts.Permissions = nil // every request was replied
		timeline.BuildRows([]*store.MessageState{msg}, timeline.RowOpts{SessionID: "s1", State: &st})
		for _, p := range parts {
			if PermissionPending(p.ID) {
				t.Fatalf("part %s still marked after the reply", p.ID)
			}
		}
	})
}
