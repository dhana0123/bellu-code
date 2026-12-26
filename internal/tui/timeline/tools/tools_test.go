package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var plainProfile = theme.Profile{NoColor: true}

func toolPart(id, tool, status string, input any, extra map[string]any) wire.Part {
	in, _ := json.Marshal(input)
	d := map[string]any{"tool": tool, "status": status, "input": json.RawMessage(in)}
	for k, v := range extra {
		d[k] = v
	}
	data, _ := json.Marshal(d)
	return wire.Part{ID: id, Type: wire.PartTool, Data: data}
}

func view(t *testing.T, tool, status string, input any, extra map[string]any) ToolView {
	t.Helper()
	v, ok := ViewOf(toolPart("p1", tool, status, input, extra))
	if !ok {
		t.Fatal("not a tool part")
	}
	return v
}

func strip(lines []string) string { return stripANSI(strings.Join(lines, "\n")) }

func TestRegistryHasThe19Tools(t *testing.T) {
	names := []string{"read", "write", "edit", "patch", "shell", "subagent", "task", "artifact", "codemode",
		"list", "glob", "grep", "webfetch", "websearch", "worktree", "schedule", "skill", "question", "todo"}
	if len(Registry) != len(names) {
		t.Fatalf("registry has %d entries", len(Registry))
	}
	for _, n := range names {
		if Registry[n] == nil {
			t.Errorf("missing renderer %s", n)
		}
	}
}

func TestLabels(t *testing.T) {
	cases := []struct {
		tool  string
		input any
		meta  map[string]any
		text  string
		run   string
	}{
		{"read", map[string]any{"filePath": "a.go", "offset": 5, "limit": 3}, nil, "Read a.go:5-7", "Reading file…"},
		{"grep", map[string]any{"pattern": "x", "path": "src"}, map[string]any{"metadata": map[string]any{"matches": 1}}, `Grep "x" in src (1 match)`, "Searching content…"},
		{"glob", map[string]any{"pattern": "*.go"}, nil, `Glob "*.go"`, "Finding files…"},
		{"websearch", map[string]any{"query": "q"}, map[string]any{"metadata": map[string]any{"provider": "exa"}}, `Web Search via Exa "q"`, "Searching web…"},
		{"todo", map[string]any{}, nil, "Cleared todos", "Updating todos…"},
		{"question", map[string]any{"questions": []any{1, 2}}, nil, "Asked 2 questions", "Asking questions…"},
		{"task", map[string]any{"agent": "build", "description": "d"}, nil, "Build Subagent — d", "Delegating…"},
		{"artifact", map[string]any{"title": "t", "n": 2}, nil, "artifact [n=2, title=t]", "artifact"},
	}
	for _, c := range cases {
		v := view(t, c.tool, "completed", c.input, c.meta)
		l := LabelFor(v)
		if l.Text != c.text || l.Running != c.run {
			t.Errorf("%s: got %q / %q, want %q / %q", c.tool, l.Text, l.Running, c.text, c.run)
		}
	}
	if DisplayName("todo") != "todowrite" || Canonical("bash") != "shell" || Canonical("apply_patch") != "patch" {
		t.Error("alias mapping wrong")
	}
}

func TestRunningShowsSpinnerAndLabel(t *testing.T) {
	v := view(t, "read", "running", map[string]any{"filePath": "a"}, nil)
	got := Render(v, RenderCtx{Width: 80, Profile: plainProfile, Elapsed: 100 * time.Millisecond})
	want := render.SpinnerFrame(100*time.Millisecond) + " Reading file…"
	if got[0] != want {
		t.Fatalf("got %q want %q", got[0], want)
	}
	v.Status = "pending"
	if Render(v, RenderCtx{Width: 80, Profile: plainProfile})[0] != render.SpinnerFrame(0)+" Reading file…" {
		t.Fatal("pending has no spinner")
	}
}

func TestErrorCardKeepsInputAndUsesErrorToken(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	p := theme.Profile{Theme: th, Mode: "dark", Depth: theme.Truecolor}
	v := view(t, "read", "error", map[string]any{"filePath": "missing.go"}, map[string]any{"error": "no such file"})
	lines := Render(v, RenderCtx{Width: 80, Profile: p})
	if !strings.Contains(strip(lines), "no such file") {
		t.Fatal("message missing")
	}
	if !strings.Contains(lines[1], "\x1b[38;2;") {
		t.Fatalf("message not painted: %q", lines[1])
	}
	if !strings.Contains(strip(lines), "input: [filePath=missing.go]") {
		t.Fatalf("input not kept: %q", strip(lines))
	}
}

func TestGenericSummaryAtMost200(t *testing.T) {
	v := view(t, "mystery", "completed", map[string]any{"a": strings.Repeat("x", 500)}, map[string]any{"output": "out"})
	if n := len([]rune(InputSummary(v))); n != MaxSummary {
		t.Fatalf("summary length %d", n)
	}
	got := strip(Render(v, RenderCtx{Width: 400, Profile: plainProfile}))
	if !strings.HasPrefix(got, "✓ mystery [a=xxx") || !strings.Contains(got, "\n  out") {
		t.Fatalf("got %q", got)
	}
}

func shellView(t *testing.T, n int) ToolView {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, fmt.Sprintf("line%d", i))
	}
	return view(t, "shell", "completed", map[string]any{"command": "ls", "workdir": "/w"},
		map[string]any{"output": strings.Join(out, "\n"), "metadata": map[string]any{"exit": 2}})
}

func TestShellTruncateExpandCollapse(t *testing.T) {
	v := shellView(t, 25)
	c := Render(v, RenderCtx{Width: 80, Profile: plainProfile})
	s := strip(c)
	for _, w := range []string{"$ ls", "cwd: /w", "exit: 2", "15 hidden lines", "line25", "line16"} {
		if !strings.Contains(s, w) {
			t.Errorf("collapsed missing %q in %q", w, s)
		}
	}
	if strings.Contains(s, "line15") {
		t.Error("collapsed shows hidden line")
	}
	e := strip(Render(v, RenderCtx{Width: 80, Profile: plainProfile, Expanded: true}))
	if !strings.Contains(e, "line1\n") || !strings.Contains(e, "collapse") {
		t.Errorf("expanded: %q", e)
	}
	if again := Render(v, RenderCtx{Width: 80, Profile: plainProfile}); strip(again) != s {
		t.Error("collapse does not return to the truncated view")
	}
}

func TestShellLimitClamp(t *testing.T) {
	for in, want := range map[int]int{0: 10, -5: 1, 1: 1, 1000: 1000, 5000: 1000} {
		if got := ClampShellLimit(in); got != want {
			t.Errorf("clamp(%d)=%d want %d", in, got, want)
		}
	}
	if ShellHidden(shellView(t, 30).Output, 1000) != 0 || ShellHidden(shellView(t, 30).Output, 1) != 29 {
		t.Error("hidden count wrong")
	}
}

func TestTodoMarkersDiffer(t *testing.T) {
	todos := []any{
		map[string]any{"content": "a", "status": "pending"},
		map[string]any{"content": "b", "status": "in_progress"},
		map[string]any{"content": "c", "status": "completed"},
	}
	v := view(t, "todo", "completed", map[string]any{"todos": todos}, nil)
	got := Render(v, RenderCtx{Width: 80, Profile: plainProfile})
	want := []string{"# Todos", "  [ ] a", "  [•] b", "  [✓] c"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestSubagentAndActivate(t *testing.T) {
	v := view(t, "subagent", "running", map[string]any{"agent": "build", "description": "fix"},
		map[string]any{"metadata": map[string]any{"session_id": "ses_child"}})
	s := strip(Render(v, RenderCtx{Width: 80, Profile: plainProfile}))
	if !strings.Contains(s, "[running]") || !strings.Contains(s, "Open session") {
		t.Fatalf("got %q", s)
	}
	if a := Activate(v); a.Kind != ActionOpenSession || a.SessionID != "ses_child" {
		t.Fatalf("action %+v", a)
	}
	n := view(t, "task", "completed", map[string]any{"description": "x"}, nil)
	if a := Activate(n); a.Kind != ActionNotice || a.Notice != NoChildNotice {
		t.Fatalf("action %+v", a)
	}
	if strings.Contains(strip(Render(n, RenderCtx{Width: 80, Profile: plainProfile})), "Open session") {
		t.Error("open link without child session")
	}
	if Activate(view(t, "read", "completed", map[string]any{}, nil)).Kind != ActionNone {
		t.Error("non-subagent activates")
	}
}

func TestEditDiffLayoutByWidth(t *testing.T) {
	v := view(t, "edit", "completed", map[string]any{"path": "a.go", "oldString": "old", "newString": "new"}, nil)
	narrow := strip(Render(v, RenderCtx{Width: 80, Profile: plainProfile}))
	wide := strip(Render(v, RenderCtx{Width: 140, Profile: plainProfile}))
	for _, s := range []string{narrow, wide} {
		if !strings.Contains(s, "← Edit a.go") || !strings.Contains(s, "old") || !strings.Contains(s, "new") {
			t.Fatalf("diff missing: %q", s)
		}
	}
	if len(strings.Split(narrow, "\n")) <= len(strings.Split(wide, "\n")) {
		t.Errorf("split layout should use fewer lines:\n%s\n--\n%s", narrow, wide)
	}
	w := view(t, "write", "completed", map[string]any{"path": "n.txt", "content": "hi"}, nil)
	if !strings.HasPrefix(strip(Render(w, RenderCtx{Width: 80, Profile: plainProfile})), "# Wrote n.txt") {
		t.Error("write header")
	}
}

func TestGroupRowRendersAndReusesBuildRows(t *testing.T) {
	msg := &store.MessageState{Meta: wire.Message{ID: "m1", Role: "assistant", TurnID: "t"}}
	for i, tool := range []string{"read", "read", "grep"} {
		msg.Parts = append(msg.Parts, store.PartState{Part: toolPart(fmt.Sprintf("p%d", i), tool, "completed",
			map[string]any{"filePath": "f", "pattern": "x"}, nil)})
	}
	rows := timeline.BuildRows([]*store.MessageState{msg}, timeline.RowOpts{Grouping: timeline.GroupAuto})
	if len(rows) != 1 || rows[0].Kind != timeline.RowToolGroup {
		t.Fatalf("rows: %+v", rows)
	}
	c := RenderRow(rows[0], RenderCtx{Width: 100, Profile: plainProfile})
	if len(c) != 1 || !strings.Contains(c[0], "Explored: 2 reads, 1 search (3 calls)") || !strings.HasPrefix(c[0], "▸") {
		t.Fatalf("collapsed: %q", c)
	}
	e := RenderRow(rows[0], RenderCtx{Width: 100, Profile: plainProfile, Expanded: true})
	if len(e) != 4 || !strings.Contains(e[1], "Read f") || !strings.Contains(e[3], "Grep") {
		t.Fatalf("expanded: %q", e)
	}
}

func TestRowPanicBecomesErrorRow(t *testing.T) {
	Registry["boom"] = func(ToolView, RenderCtx) []string { panic("kaboom") }
	defer delete(Registry, "boom")
	row := timeline.Row{Kind: timeline.RowTool, ID: "m/p", Parts: []wire.Part{toolPart("p", "boom", "completed", map[string]any{}, nil)}}
	got := RenderRow(row, RenderCtx{Width: 80, Profile: plainProfile})
	if len(got) != 1 || !strings.Contains(got[0], "kaboom") || !strings.Contains(got[0], "m/p") {
		t.Fatalf("got %q", got)
	}
	ok := timeline.Row{Kind: timeline.RowTool, ID: "m/q", Parts: []wire.Part{toolPart("q", "read", "completed", map[string]any{"filePath": "a"}, nil)}}
	if strings.Contains(strip(RenderRow(ok, RenderCtx{Width: 80, Profile: plainProfile})), "failed") {
		t.Error("other rows affected")
	}
}

func TestLinesFitWidth(t *testing.T) {
	v := shellView(t, 40)
	for _, w := range []int{10, 33, 80} {
		for _, l := range Render(v, RenderCtx{Width: w, Profile: plainProfile}) {
			if render.Width(l) > w {
				t.Errorf("width %d: line %q too wide", w, l)
			}
		}
	}
}
