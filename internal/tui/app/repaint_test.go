package app

import (
	"encoding/json"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/tui/api"
)

func toolPartEvent(id, status string) api.EventMsg {
	data, _ := json.Marshal(map[string]any{"part": map[string]any{
		"id": id, "message_id": "m1", "session_id": "s1", "type": "tool",
		"data": map[string]any{"tool": "bash", "status": status},
	}})
	return api.EventMsg{Type: event.TypeMessagePartUpdate, Data: data}
}

func countClears(cmds []command) int {
	n := 0
	for _, c := range cmds {
		if c.clear {
			n++
		}
	}
	return n
}

// Property: over random sequences of tool part status updates, the model
// issues one ClearScreen per distinct part reaching completed or error when
// RepaintAfterTools is on, and none when it is off.
// **Validates: Requirements 2.5, 3.8, 3.9**
func TestRepaintOncePerToolCompletion(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		on := rapid.Bool().Draw(t, "on")
		m := New(Options{RepaintAfterTools: on})
		ids := []string{"p1", "p2", "p3", "p4", "p5"}
		statuses := []string{"pending", "running", "completed", "error"}
		done := map[string]bool{}
		clears := 0
		n := rapid.IntRange(0, 40).Draw(t, "n")
		for i := 0; i < n; i++ {
			id := rapid.SampledFrom(ids).Draw(t, "id")
			st := rapid.SampledFrom(statuses).Draw(t, "status")
			if st == "completed" || st == "error" {
				done[id] = true
			}
			clears += countClears(m.apply(eventIn{toolPartEvent(id, st)}))
		}
		want := 0
		if on {
			want = len(done)
		}
		if clears != want {
			t.Fatalf("clears = %d, want %d (on=%v)", clears, want, on)
		}
	})
}

func TestRepaintOnScanFinished(t *testing.T) {
	line := func(pct int) api.EventMsg {
		l, _ := json.Marshal(map[string]any{"type": "progress", "ts": "t1", "percent": pct})
		d, _ := json.Marshal(map[string]string{"root": "/r", "line": string(l)})
		return api.EventMsg{Type: event.TypeScanProgress, Data: d}
	}
	g := repaintGuard{enabled: true}
	if g.needRepaint(line(50)) {
		t.Fatal("repaint at 50%")
	}
	if !g.needRepaint(line(100)) {
		t.Fatal("no repaint at 100%")
	}
	if g.needRepaint(line(100)) {
		t.Fatal("second repaint for the same scan end")
	}
	off := repaintGuard{}
	if off.needRepaint(line(100)) {
		t.Fatal("repaint while disabled")
	}
}
