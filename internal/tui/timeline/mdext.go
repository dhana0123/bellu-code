package timeline

import "strings"

// The math and diagram renderers of Requirement 22.33 to 22.36. They draw
// through the hooks of md_registry.go; when `tui.markdown_source` is on the
// Timeline does not call the Markdown renderer at all (RenderText), so the
// source shows as written. A formula or diagram that cannot be drawn returns
// ok=false and the ordinary code block shows the source.
func init() {
	for _, lang := range []string{"latex", "math", "$$"} {
		RegisterCodeBlockRenderer(lang, mathBlockRenderer)
	}
	RegisterCodeBlockRenderer("mermaid", mermaidRenderer)
	RegisterInlineHook(mathInlineHook)
}

// mermaidRenderer draws a flowchart or a sequence diagram.
func mermaidRenderer(ctx CodeBlockCtx) ([]string, bool) {
	return cachedDraw(ctx, func(src string) ([]string, bool) {
		switch kind := mermaidKind(src); kind {
		case "flow":
			return RenderFlow(src, ctx.Width, ctx.Profile)
		case "sequence":
			return RenderSequence(src, ctx.Width, ctx.Profile)
		}
		return nil, false
	})
}

// mermaidKind names the diagram type of the first line that is not blank or
// a comment: "flow", "sequence" or "".
func mermaidKind(src string) string {
	for _, l := range strings.Split(src, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "%%") {
			continue
		}
		f := strings.Fields(l)
		switch {
		case f[0] == "graph" || f[0] == "flowchart":
			return "flow"
		case strings.TrimSuffix(f[0], ";") == "sequenceDiagram":
			return "sequence"
		}
		return ""
	}
	return ""
}
