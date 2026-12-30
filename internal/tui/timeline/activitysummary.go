package timeline

import (
	"strconv"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// ActivityCounts is the number of parts of an Activity_Summary by kind, in the
// order the summary lists them (Requirement 22.7).
type ActivityCounts struct {
	Commands, Edits, Reads, Searches, Thoughts, Other int
}

var (
	commandTools = map[string]bool{"bash": true, "shell": true, "codemode": true, "command": true, "exec": true}
	editTools    = map[string]bool{"edit": true, "write": true, "patch": true, "apply_patch": true, "multiedit": true, "notebookedit": true}
	readTools    = map[string]bool{"read": true, "list": true, "ls": true, "view": true}
	searchTools  = map[string]bool{"glob": true, "grep": true, "websearch": true, "webfetch": true, "seek": true, "codesearch": true, "search": true}
)

// CountActivity counts parts by kind: a tool part by its tool name, a
// reasoning part as a thought, and any other part (instruction loads such as
// skills, notices, tasks) as other. Every part counts once.
func CountActivity(parts []wire.Part) ActivityCounts {
	var c ActivityCounts
	for _, p := range parts {
		switch {
		case p.Type == wire.PartReasoning:
			c.Thoughts++
		case p.Type == wire.PartTool:
			t, _ := p.Tool()
			switch n := strings.ToLower(t.Tool); {
			case commandTools[n]:
				c.Commands++
			case editTools[n]:
				c.Edits++
			case readTools[n]:
				c.Reads++
			case searchTools[n]:
				c.Searches++
			default:
				c.Other++
			}
		default:
			c.Other++
		}
	}
	return c
}

// Total is the number of parts counted.
func (c ActivityCounts) Total() int {
	return c.Commands + c.Edits + c.Reads + c.Searches + c.Thoughts + c.Other
}

// Text lists the non-zero counts in the order commands, edits, reads,
// searches, thoughts and other: `2 commands, 1 edit, 3 reads`.
func (c ActivityCounts) Text() string {
	var parts []string
	add := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, strconv.Itoa(n)+" "+many)
		}
	}
	add(c.Commands, "command", "commands")
	add(c.Edits, "edit", "edits")
	add(c.Reads, "read", "reads")
	add(c.Searches, "search", "searches")
	add(c.Thoughts, "thought", "thoughts")
	add(c.Other, "other", "other")
	return strings.Join(parts, ", ")
}

// ActivityHeader is the first line of an Activity_Summary row: `▸ 2 commands,
// 3 reads`, with `▾` while the row is expanded.
func ActivityHeader(row Row, expanded bool) string {
	arrow := "▸"
	if expanded {
		arrow = "▾"
	}
	text := CountActivity(row.Parts).Text()
	if text == "" {
		text = "activity"
	}
	return arrow + " " + text
}

// ChildRenderer draws one row folded into an Activity_Summary. The Session_View
// sets it because the tool renderers live in a package that imports this one.
type ChildRenderer func(row Row, ctx RowRenderCtx) []string

var childRender struct {
	mu sync.RWMutex
	fn ChildRenderer
}

// SetChildRenderer sets the renderer of the rows inside an Activity_Summary.
// Without one the summary shows its header only.
func SetChildRenderer(fn ChildRenderer) {
	childRender.mu.Lock()
	childRender.fn = fn
	childRender.mu.Unlock()
}

// ActivityLines draws an Activity_Summary row: the header, then (expanded) every
// child row indented by two cells, or (collapsed) only the children that hold
// a pinned part (failed, awaiting permission, open request), which stay visible.
func ActivityLines(row Row, ctx RowRenderCtx) []string {
	lines := []string{render.Truncate(ActivityHeader(row, ctx.Expanded), ctx.Width)}
	childRender.mu.RLock()
	fn := childRender.fn
	childRender.mu.RUnlock()
	if fn == nil {
		return lines
	}
	pinned := map[string]bool{}
	for _, p := range row.Pinned {
		pinned[p.ID] = true
	}
	cctx := ctx
	cctx.Expanded = false
	cctx.Width = max(ctx.Width-2, 1)
	for _, c := range row.Children {
		if !ctx.Expanded && !holdsPinned(c, pinned) {
			continue
		}
		for _, l := range fn(c, cctx) {
			lines = append(lines, render.Truncate("  "+l, ctx.Width))
		}
	}
	return lines
}

func holdsPinned(c Row, pinned map[string]bool) bool {
	for _, p := range c.Pinned {
		if pinned[p.ID] {
			return true
		}
	}
	if c.Kind == RowToolGroup {
		return false
	}
	for _, p := range c.Parts {
		if pinned[p.ID] {
			return true
		}
	}
	return false
}

func init() {
	RegisterLineDecorator(func(row Row, ctx RowRenderCtx, lines []string) []string {
		if row.Kind != RowActivity {
			return lines
		}
		return ActivityLines(row, ctx)
	})
}
