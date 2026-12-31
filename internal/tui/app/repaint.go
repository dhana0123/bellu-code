package app

import (
	"encoding/json"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// repaintSeenLimit bounds the set of completions already repainted; the set
// is cleared when it grows past it.
const repaintSeenLimit = 4096

// repaintGuard decides when the embedded Windows TUI forces one full repaint:
// once per tool part reaching completed or error, and once per scan finishing.
// A foreign console write (a child or logger that still reaches conhost) then
// lasts only until the next completion (Requirements 2.5, 3.8, 3.9).
type repaintGuard struct {
	enabled bool
	seen    map[string]struct{}
}

// needRepaint reports whether ev should trigger a full repaint, and records
// the completion so a repeat of it does not.
func (g *repaintGuard) needRepaint(ev api.EventMsg) bool {
	if g == nil || !g.enabled {
		return false
	}
	key, ok := completionKey(ev)
	if !ok {
		return false
	}
	if g.seen == nil || len(g.seen) >= repaintSeenLimit {
		g.seen = map[string]struct{}{}
	}
	if _, dup := g.seen[key]; dup {
		return false
	}
	g.seen[key] = struct{}{}
	return true
}

// completionKey names the completion ev reports: a tool part in a final
// state, a scan at 100 percent, or a job in a final state.
func completionKey(ev api.EventMsg) (string, bool) {
	switch ev.Type {
	case event.TypeMessagePartUpdate:
		var d wire.PartUpdatedData
		if json.Unmarshal(ev.Data, &d) != nil || d.Part.ID == "" {
			return "", false
		}
		t, ok := d.Part.Tool()
		if !ok || (t.Status != "completed" && t.Status != "error") {
			return "", false
		}
		return "part:" + d.Part.ID, true
	case event.TypeScanProgress:
		var d struct {
			Root string `json:"root"`
			Line string `json:"line"`
		}
		if json.Unmarshal(ev.Data, &d) != nil {
			return "", false
		}
		var line struct {
			TS      string `json:"ts"`
			Percent *int   `json:"percent"`
		}
		if json.Unmarshal([]byte(d.Line), &line) != nil || line.Percent == nil || *line.Percent < 100 {
			return "", false
		}
		return "scan:" + d.Root + ":" + line.TS, true
	case event.TypeJobUpdated:
		var d struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.ID == "" {
			return "", false
		}
		switch d.Status {
		case "succeeded", "failed", "cancelled", "completed", "error":
			return "job:" + d.ID, true
		}
	}
	return "", false
}
