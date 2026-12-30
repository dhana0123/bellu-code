package tools

import (
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// RenderGroup renders a tool_group row built by timeline.BuildRows. Collapsed
// it is one header with the call count; pinned parts stay visible below it.
// Expanded it lists each call.
func RenderGroup(row timeline.Row, ctx RenderCtx) []string {
	views := viewsOf(row.Parts)
	failed, running := 0, ""
	for _, v := range views {
		if v.Status == "error" {
			failed++
		}
		if running == "" && v.Status == "running" {
			running = v.Tool
		}
	}
	arrow := "▸"
	if ctx.Expanded {
		arrow = "▾"
	}
	// As on the Web_App: the chevron and the muted label, then the running
	// tool and the failed count in the error token.
	head := paintToken(ctx.Profile, "text-weak", arrow+" "+ExplorationLabel(views))
	if running != "" {
		head += "  " + render.SpinnerFrame(ctx.Elapsed) + " " + running
	}
	if failed > 0 {
		head += "  " + paintErr(ctx.Profile, fmt.Sprintf("%d failed", failed))
	}
	lines := []string{head}
	child := ctx
	child.Expanded = false
	if ctx.Expanded {
		for _, v := range views {
			c := child
			c.Expanded = v.Status == "error" // a failed call shows its error
			lines = append(lines, indent(Render(v, c), 2)...)
		}
		return fit(lines, ctx.width())
	}
	for _, v := range viewsOf(row.Pinned) {
		lines = append(lines, indent(Render(v, child), 2)...)
	}
	return fit(lines, ctx.width())
}

func viewsOf(parts []wire.Part) []ToolView {
	var out []ToolView
	for _, p := range parts {
		if v, ok := ViewOf(p); ok {
			out = append(out, v)
		}
	}
	return out
}

// RenderRow renders a tool or tool_group row. A panic in the renderer becomes
// an error row for that row only. Other row kinds return nil: they are not
// tool rows.
func RenderRow(row timeline.Row, ctx RenderCtx) (lines []string) {
	switch row.Kind {
	case timeline.RowTool, timeline.RowToolGroup:
	default:
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			lines = ErrorRow(ctx.Profile, ctx.width(), fmt.Sprintf("row %s failed to render: %v", row.ID, r))
		}
	}()
	if row.Kind == timeline.RowToolGroup {
		return RenderGroup(row, ctx)
	}
	if len(row.Parts) == 0 {
		return ErrorRow(ctx.Profile, ctx.width(), "row "+row.ID+" has no part")
	}
	v, ok := ViewOf(row.Parts[0])
	if !ok {
		return ErrorRow(ctx.Profile, ctx.width(), "row "+row.ID+" is not a tool call")
	}
	return Render(v, ctx)
}

// ErrorRow is the row shown in place of a row whose renderer failed.
func ErrorRow(p theme.Profile, width int, msg string) []string {
	var out []string
	for _, l := range strings.Split(msg, "\n") {
		out = append(out, render.Truncate(paintErr(p, "✗ "+l), max(width, 1)))
	}
	return out
}
