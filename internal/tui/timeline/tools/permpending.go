package tools

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Pending permission requests and tool rows (Requirements 22.37 and 22.38).
//
// The Core permission request holds a tool name and a target but no call
// identifier, so PendingTool links a request to a tool part by those two
// values. The post-row pass below runs it for the pending requests of the
// session and keeps the part ids it marked; Header draws a marked row with the
// glyph `?` in the `warning` token instead of the spinner.

// PendingTool links each request to a part. The result holds one entry per
// request: the index in parts of the part the request marks, or -1 when none
// matches. A request marks the earliest part of its session whose status is
// `running`, whose tool name equals the request tool and whose input holds the
// request target as a value, and that no earlier request marked.
func PendingTool(requests []wire.PermissionRequest, parts []wire.Part) []int {
	out := make([]int, len(requests))
	taken := make(map[int]bool, len(requests))
	views := make([]*ToolView, len(parts))
	for i, r := range requests {
		out[i] = -1
		if r.Tool == "" || r.Target == "" {
			continue
		}
		for j, p := range parts {
			if taken[j] || (p.SessionID != "" && r.SessionID != "" && p.SessionID != r.SessionID) {
				continue
			}
			if views[j] == nil {
				v, ok := ViewOf(p)
				if !ok {
					v = ToolView{}
				}
				views[j] = &v
			}
			v := views[j]
			if v.Status != "running" || v.Tool != r.Tool || !inputHolds(p, r.Target) {
				continue
			}
			taken[j], out[i] = true, j
			break
		}
	}
	return out
}

// inputHolds reports whether a string value of the tool input is the target or
// contains it.
func inputHolds(p wire.Part, target string) bool {
	var d struct {
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(p.Data, &d) != nil || len(d.Input) == 0 {
		return false
	}
	var in any
	if json.Unmarshal(d.Input, &in) != nil {
		return false
	}
	if s, ok := in.(string); ok { // input kept as encoded text while it streams
		var inner any
		if json.Unmarshal([]byte(s), &inner) == nil {
			in = inner
		} else {
			return strings.Contains(s, target)
		}
	}
	return holds(in, target, 0)
}

func holds(v any, target string, depth int) bool {
	if depth > 8 {
		return false
	}
	switch x := v.(type) {
	case string:
		return x == target || strings.Contains(x, target)
	case []any:
		for _, e := range x {
			if holds(e, target, depth+1) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if holds(e, target, depth+1) {
				return true
			}
		}
	}
	return false
}

var pending = struct {
	mu  sync.RWMutex
	set map[string]map[string]bool // session id -> marked part ids
}{set: map[string]map[string]bool{}}

// PermissionPending reports whether a pending permission request marks the tool
// part with this id.
func PermissionPending(partID string) bool {
	if partID == "" {
		return false
	}
	pending.mu.RLock()
	defer pending.mu.RUnlock()
	for _, s := range pending.set {
		if s[partID] {
			return true
		}
	}
	return false
}

func setPending(session string, marked map[string]bool) {
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if len(marked) == 0 {
		delete(pending.set, session)
		return
	}
	pending.set[session] = marked
}

// Row version tags. A tool row that a pass changes gets a version that holds
// the original version and a tag, so the render cache never serves lines drawn
// for another tag. Every tool row carries one, even with tag 0, so two
// different (version, tag) pairs never give the same number.
const (
	tagPending = 1
	tagShift   = 1 // the preview height h (4..8) is stored above the pending bit
	tagSpan    = 32
)

func tagged(version, tag int) int { return version*tagSpan + tag }

// toolRowExt is the Row.Ext of a tool row that has previews.
type toolRowExt struct {
	// H is the preview height in rows.
	H int
}

func init() {
	timeline.RegisterPostRows(toolRowsPass)
}

// toolRowsPass marks the tool rows that wait for a permission and the rows with
// image previews. It leaves the other rows alone.
func toolRowsPass(rows []timeline.Row, ctx timeline.RowCtx) []timeline.Row {
	var marked map[string]bool
	if ctx.State != nil && ctx.SessionID != "" {
		var reqs []wire.PermissionRequest
		for _, r := range ctx.State.Prompts.Permissions {
			if r.SessionID == ctx.SessionID {
				reqs = append(reqs, r)
			}
		}
		marked = markedParts(reqs, ctx)
		setPending(ctx.SessionID, marked)
	}
	previews, h := previewsOn(ctx)
	out := make([]timeline.Row, len(rows))
	copy(out, rows)
	for i, r := range out {
		if r.Kind != timeline.RowTool && r.Kind != timeline.RowToolGroup {
			continue
		}
		tag := 0
		for _, p := range append(append([]wire.Part(nil), r.Parts...), r.Pinned...) {
			if marked[p.ID] {
				tag |= tagPending
				break
			}
		}
		if previews && r.Kind == timeline.RowTool && r.Ext == nil && len(r.Parts) == 1 && countToolImages(r.Parts[0], r.Version) > 0 {
			tag |= h << tagShift
			r.Ext = toolRowExt{H: h}
		}
		r.Version = tagged(r.Version, tag)
		out[i] = r
	}
	return out
}

func markedParts(reqs []wire.PermissionRequest, ctx timeline.RowCtx) map[string]bool {
	if len(reqs) == 0 {
		return nil
	}
	var parts []wire.Part
	for _, m := range ctx.Messages {
		if m == nil {
			continue
		}
		for _, ps := range m.Parts {
			if ps.Part.Type == wire.PartTool {
				parts = append(parts, ps.Part)
			}
		}
	}
	marked := map[string]bool{}
	for _, idx := range PendingTool(reqs, parts) {
		if idx >= 0 {
			marked[parts[idx].ID] = true
		}
	}
	return marked
}
