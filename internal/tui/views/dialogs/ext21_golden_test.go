package dialogs

// Tests of the Requirement 21 dialogs (task 22.33) next to their golden frames
// in internal/tui/golden (ext21_dialog_*): every dialog of the Open, Fork,
// Skills, MCP, Export, Export result, Worktree name and Shell output flows
// keeps each row inside its width at narrow and wide sizes, and the MCP list
// draws a server the Core reports as failed with authentication required in
// the `warning` token (Requirement 21.62).

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

type renderer interface{ Render(w, h int) []string }

func ext21Dialogs(t *testing.T) map[string]renderer {
	t.Helper()
	now := time.UnixMilli(10_000_000)
	long := strings.Repeat("a very long title that does not fit ", 4)

	open := NewOpenDialog(store.NewState(), now)
	open.Update(OpenLoaded{
		Sessions: []wire.SessionInfo{{ID: "s1", Title: long, TimeUpdated: 9_000_000, Busy: true}},
		Projects: []OpenProject{{ID: "p1", Name: long, Root: "/home/u/" + long, Updated: 1}},
	})

	fork := NewForkDialog(forkState(), "s1", now)

	skills := NewSkillPicker(store.NewState(), "s1")
	skills.Update(SkillsLoaded{Skills: []SkillRow{{Name: "review", Description: long, Scope: "project"}}})

	mcp := NewMCPListFor(store.NewState())
	mcp.Update(MCPLoaded{Servers: []MCPServer{
		{Name: "github", Status: "connected", Tools: 12},
		{Name: "linear", Status: "failed", Error: long},
		{Name: "notion", Status: "failed", Auth: "required"},
	}})

	shell := NewShellOutput(store.NewState(), "sh1", "make "+long)
	code := 2
	shell.Update(ShellPolled{ID: "sh1", Command: "make " + long, Status: "exited", ExitCode: &code,
		Output: long + "\nsecond line\n", Cursor: 100, Omitted: true, First: true})

	return map[string]renderer{
		"open":          open,
		"fork":          fork,
		"skills":        skills,
		"mcp":           mcp,
		"export":        NewExportOptions(store.NewState(), "s1"),
		"export_result": NewExportResult(store.NewState(), "/home/u/proj/"+long+".md", 2048, ""),
		"export_error":  NewExportResult(store.NewState(), "", 0, "permission denied: "+long),
		"worktree_name": NewWorktreeName(store.NewState(), "s1", "p1", rand.New(rand.NewPCG(1, 2))),
		"shell_output":  shell,
	}
}

func TestExt21DialogsKeepRowsInsideTheirWidth(t *testing.T) {
	for name, d := range ext21Dialogs(t) {
		for _, sz := range [][2]int{{24, 8}, {40, 12}, {70, 20}, {116, 36}} {
			rows := d.Render(sz[0], sz[1])
			if len(rows) == 0 {
				t.Errorf("%s at %dx%d drew nothing", name, sz[0], sz[1])
			}
			if len(rows) > sz[1] {
				t.Errorf("%s at %dx%d drew %d rows", name, sz[0], sz[1], len(rows))
			}
			for i, r := range rows {
				if w := render.Width(r); w > sz[0] {
					t.Errorf("%s at %dx%d: row %d is %d cells: %q", name, sz[0], sz[1], i, w, r)
				}
			}
		}
	}
}

func TestMCPFailedServerThatNeedsAuthIsAWarning(t *testing.T) {
	s := MCPServer{Name: "notion", Status: "failed", Auth: "required", Error: "authentication required (HTTP 401)"}
	if tok := MCPStatusToken(s); tok != tokWarning {
		t.Fatalf("token %s, want warning", tok)
	}
	if txt := MCPStatusText(s); txt != "needs authentication" {
		t.Fatalf("text %q", txt)
	}
	// A failed server without an authentication need stays an error.
	if tok := MCPStatusToken(MCPServer{Status: "failed", Auth: "none"}); tok != tokError {
		t.Fatalf("plain failure token %s", tok)
	}
	// A connected server that once needed authentication is connected.
	if tok := MCPStatusToken(MCPServer{Status: "connected", Auth: "required"}); tok != tokSuccess {
		t.Fatalf("connected token %s", tok)
	}
}
