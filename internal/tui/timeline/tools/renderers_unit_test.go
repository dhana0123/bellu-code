package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// rendererCase describes one tool name: an input, the running label shown
// with the spinner, the first line of a completed call, and the label text
// that heads the error card.
type rendererCase struct {
	tool    string
	input   map[string]any
	running string
	done    string
	failed  string
}

var rendererCases = []rendererCase{
	{"read", map[string]any{"filePath": "a.go"}, "Reading file…", "→ Read a.go", "Read a.go"},
	{"write", map[string]any{"filePath": "a.go", "content": "hi"}, "Preparing write…", "# Wrote a.go", "Write a.go"},
	{"edit", map[string]any{"filePath": "a.go", "oldString": "a", "newString": "b"}, "edit", "← Edit a.go", "edit"},
	{"patch", map[string]any{"filePath": "a.go"}, "patch", "← Patched a.go", "patch"},
	{"shell", map[string]any{"command": "ls"}, "shell", "$ ls", "shell"},
	{"subagent", map[string]any{"agent": "build", "description": "d"}, "Delegating…", "✓ Build Subagent — d", "Build Subagent — d"},
	{"task", map[string]any{"agent": "build", "description": "d"}, "Delegating…", "✓ Build Subagent — d", "Build Subagent — d"},
	{"artifact", map[string]any{"title": "t"}, "artifact", "✓ artifact [title=t]", "artifact"},
	{"codemode", map[string]any{"code": "x"}, "codemode", "✓ codemode [code=x]", "codemode"},
	{"list", map[string]any{"path": "src"}, "list", "✓ list [path=src]", "list"},
	{"glob", map[string]any{"pattern": "*.go"}, "Finding files…", `✱ Glob "*.go"`, `Glob "*.go"`},
	{"grep", map[string]any{"pattern": "x"}, "Searching content…", `✱ Grep "x"`, `Grep "x"`},
	{"webfetch", map[string]any{"url": "https://e.com"}, "Fetching from the web…", "% WebFetch https://e.com", "WebFetch https://e.com"},
	{"websearch", map[string]any{"query": "q"}, "Searching web…", `◈ Web Search "q"`, `Web Search "q"`},
	{"worktree", map[string]any{"action": "list"}, "worktree", "✓ worktree list — ok", "worktree"},
	{"schedule", map[string]any{"action": "list"}, "schedule", "✓ schedule list — ok", "schedule"},
	{"skill", map[string]any{"name": "s"}, "Loading skill…", `→ Skill "s"`, `Skill "s"`},
	{"question", map[string]any{"questions": []any{"q"}}, "Asking questions…", "→ Asked 1 question", "Asked 1 question"},
	{"todo", map[string]any{}, "Updating todos…", "⚙ Cleared todos", "Todo update failed"},
	{"mystery", map[string]any{"a": "b"}, "mystery", "✓ mystery [a=b]", "mystery [a=b]"},
}

func TestEachToolRendererInEveryState(t *testing.T) {
	if len(rendererCases) != 20 {
		t.Fatalf("want 19 registered names plus the fallback, have %d cases", len(rendererCases))
	}
	for _, c := range rendererCases {
		t.Run(c.tool, func(t *testing.T) {
			if _, ok := Registry[c.tool]; ok != (c.tool != "mystery") {
				t.Fatalf("registry membership of %s is %v", c.tool, ok)
			}
			ctx := RenderCtx{Width: 200, Profile: plainProfile, Elapsed: 250 * time.Millisecond}
			spin := render.SpinnerFrame(ctx.Elapsed) + " "

			for _, status := range []string{"pending", "running"} {
				v := view(t, c.tool, status, c.input, nil)
				first := Render(v, ctx)[0]
				if !strings.HasPrefix(first, spin+c.running) {
					t.Errorf("%s: first line %q, want prefix %q", status, first, spin+c.running)
				}
			}

			v := view(t, c.tool, "completed", c.input, map[string]any{"output": "ok"})
			lines := Render(v, ctx)
			if len(lines) == 0 || !strings.HasPrefix(stripANSI(lines[0]), c.done) {
				t.Errorf("completed: lines %q, want first line prefix %q", lines, c.done)
			}
			if strings.HasPrefix(lines[0], spin) {
				t.Errorf("completed row still shows a spinner: %q", lines[0])
			}

			v = view(t, c.tool, "error", c.input, map[string]any{"error": "boom"})
			ectx := ctx
			ectx.Expanded = true
			text := strip(Render(v, ectx))
			if !strings.HasPrefix(text, "✗ ") || !strings.Contains(strings.SplitN(text, "\n", 2)[0], c.failed) {
				t.Errorf("failed: card heading wrong in %q", text)
			}
			if !strings.Contains(text, "boom") || !strings.Contains(text, "input: ") {
				t.Errorf("failed: message or input missing in %q", text)
			}
		})
	}
}

func TestEachToolRendererFitsWidth(t *testing.T) {
	long := strings.Repeat("wide-", 30)
	for _, c := range rendererCases {
		in := map[string]any{}
		for k, val := range c.input {
			in[k] = val
		}
		in["extra"] = long
		for _, status := range []string{"pending", "running", "completed", "error"} {
			for _, w := range []int{12, 24, 60} {
				v := view(t, c.tool, status, in, map[string]any{"output": long + "\n" + long, "error": long})
				for _, expanded := range []bool{false, true} {
					ctx := RenderCtx{Width: w, Profile: plainProfile, Expanded: expanded}
					for i, l := range Render(v, ctx) {
						if got := render.Width(stripANSI(l)); got > w {
							t.Errorf("%s/%s width %d line %d is %d wide: %q", c.tool, status, w, i, got, l)
						}
					}
				}
			}
		}
	}
}
