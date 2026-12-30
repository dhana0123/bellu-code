package tools

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func todoFixture(t *testing.T, status string) ToolView {
	todos := []any{
		map[string]any{"content": "pending item", "status": "pending"},
		map[string]any{"content": "active item", "status": "in_progress"},
		map[string]any{"content": "done item", "status": "completed"},
		map[string]any{"content": "dropped item", "status": "cancelled"},
	}
	return view(t, "todo", status, map[string]any{"todos": todos}, nil)
}

func TestTodoMarkersAndStrikeThrough(t *testing.T) {
	got := Render(todoFixture(t, "completed"), RenderCtx{Width: 80, Profile: plainProfile})
	want := []string{"# Todos", "  [ ] pending item", "  [•] active item", "  [✓] done item", "  [-] \x1b[9mdropped item\x1b[29m"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestTodoColors(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	p := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	sgr := func(tok theme.Token) string {
		c, err := th.Color(theme.Dark, tok)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", c.R, c.G, c.B)
	}
	lines := Render(todoFixture(t, "completed"), RenderCtx{Width: 80, Profile: p})
	if len(lines) != 5 {
		t.Fatalf("lines %q", lines)
	}
	if !strings.HasPrefix(lines[2], sgr("warning")+"  [•]") {
		t.Errorf("in-progress row is not in warning: %q", lines[2])
	}
	for _, i := range []int{1, 3, 4} {
		if !strings.HasPrefix(lines[i], sgr("text-weak")) {
			t.Errorf("row %d is not in text-weak: %q", i, lines[i])
		}
	}
	if !strings.Contains(lines[4], "\x1b[9mdropped item") || strings.Contains(lines[3], "\x1b[9m") {
		t.Errorf("only the cancelled row is struck through: %q %q", lines[3], lines[4])
	}
}

func TestTodoWhileRunningIsOneInlineRow(t *testing.T) {
	for _, st := range []string{"pending", "running"} {
		got := Render(todoFixture(t, st), RenderCtx{Width: 80, Profile: plainProfile})
		if len(got) != 1 || strings.Contains(got[0], "# Todos") {
			t.Errorf("%s: %q", st, got)
		}
	}
}

func TestSubagentLabelHasModelAndCost(t *testing.T) {
	v := view(t, "subagent", "completed", map[string]any{"agent": "build", "description": "fix it"},
		map[string]any{"metadata": map[string]any{"session_id": "ses_c", "model": "claude-x", "cost": 0.5}})
	got := strip(Render(v, RenderCtx{Width: 120, Profile: plainProfile}))
	if !strings.Contains(got, "Build Subagent — fix it · claude-x · $0.50") || !strings.Contains(got, "Open session") {
		t.Fatalf("got %q", got)
	}
	bare := view(t, "subagent", "completed", map[string]any{"agent": "build", "description": "fix it"}, nil)
	line := strip(Render(bare, RenderCtx{Width: 120, Profile: plainProfile}))
	if strings.Contains(line, "·") || strings.Contains(line, "$") || strings.Contains(line, "Open session") {
		t.Fatalf("model, cost or action shown without data: %q", line)
	}
}
