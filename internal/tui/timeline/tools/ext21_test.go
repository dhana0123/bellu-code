package tools

// Unit tests of the todo and subagent rows (Requirements 21.87 and 21.89, task
// 22.33) for the cases todo_subagent_test.go leaves open. The golden frames
// ext21_todo_row_* and ext21_subagent_row_* in internal/tui/golden show the
// rows inside the Timeline.

import (
	"strings"
	"testing"
)

func TestTodoPrefersTheMetadataList(t *testing.T) {
	v := view(t, "todo", "completed",
		map[string]any{"todos": []any{map[string]any{"content": "from input", "status": "pending"}}},
		map[string]any{"metadata": map[string]any{"todos": []any{
			map[string]any{"content": "from metadata", "status": "completed"},
		}}})
	got := strip(Render(v, RenderCtx{Width: 80, Profile: plainProfile}))
	if !strings.Contains(got, "[✓] from metadata") || strings.Contains(got, "from input") {
		t.Fatalf("got %q", got)
	}
}

func TestMalformedTodoListFallsBackToTheInlineRow(t *testing.T) {
	for name, todos := range map[string]any{
		"not a list":     "oops",
		"item not a map": []any{"x"},
		"no status":      []any{map[string]any{"content": "a"}},
		"empty":          []any{},
	} {
		v := view(t, "todo", "completed", map[string]any{"todos": todos}, nil)
		got := Render(v, RenderCtx{Width: 80, Profile: plainProfile})
		if len(got) != 1 || strings.Contains(got[0], "# Todos") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestTodoWithoutColorKeepsTheStrikeThrough(t *testing.T) {
	got := Render(todoFixture(t, "completed"), RenderCtx{Width: 80, Profile: plainProfile})
	for i, l := range got {
		if strings.Contains(l, "\x1b[38") {
			t.Errorf("row %d has a color without a theme: %q", i, l)
		}
	}
	if !strings.Contains(got[4], "\x1b[9mdropped item\x1b[29m") {
		t.Fatalf("cancelled row %q", got[4])
	}
}

func TestTaskToolIsASubagentRow(t *testing.T) {
	v := view(t, "task", "completed", map[string]any{"subagent_type": "review", "description": "check the parser"},
		map[string]any{"metadata": map[string]any{"session_id": "child1", "model": "m1", "cost": 0.0123}})
	got := strip(Render(v, RenderCtx{Width: 120, Profile: plainProfile}))
	if !strings.Contains(got, "Review Subagent — check the parser · m1 · $0.01") || !strings.Contains(got, "Open session") {
		t.Fatalf("got %q", got)
	}
	if a := Activate(v); a.Kind != ActionOpenSession || a.SessionID != "child1" {
		t.Fatalf("activate %+v", a)
	}
}

func TestSubagentRowOmitsEachMissingPart(t *testing.T) {
	cases := []struct {
		meta map[string]any
		want string
		not  []string
	}{
		{map[string]any{"cost": 0.5}, "Build Subagent — fix it · $0.50", []string{"·  ·"}},
		{map[string]any{"model": "m2"}, "Build Subagent — fix it · m2", []string{"$"}},
		{map[string]any{"model": "m2", "cost": 0.0}, "Build Subagent — fix it · m2", []string{"$"}},
	}
	for _, c := range cases {
		v := view(t, "subagent", "completed", map[string]any{"agent": "build", "description": "fix it"},
			map[string]any{"metadata": c.meta})
		got := strip(Render(v, RenderCtx{Width: 120, Profile: plainProfile}))
		if !strings.Contains(got, c.want) {
			t.Errorf("%v: got %q", c.meta, got)
		}
		for _, n := range c.not {
			if strings.Contains(got, n) {
				t.Errorf("%v: %q in %q", c.meta, n, got)
			}
		}
		if strings.Contains(got, "Open session") {
			t.Errorf("%v: open action without a child session: %q", c.meta, got)
		}
		if a := Activate(v); a.Kind != ActionNotice || a.Notice != NoChildNotice {
			t.Errorf("%v: activate %+v", c.meta, a)
		}
	}
}
