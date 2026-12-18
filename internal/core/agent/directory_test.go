package agent_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// A session switched to another folder reads, writes and runs commands there;
// without a folder the project root is used.
func TestToolboxUsesSessionDirectory(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	wt, _ := filepath.EvalSymlinks(t.TempDir())
	for dir, text := range map[string]string{root: "main copy", wt: "worktree copy"} {
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := tool.NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, tool.NewRead(paths), tool.NewWrite(paths), tool.NewShell(paths))
	box.PathsFor = func(dir string) (*tool.Paths, error) { return paths.In(dir) }

	run := func(dir, name string, args map[string]any) string {
		t.Helper()
		ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "s", Directory: dir})
		raw, _ := json.Marshal(args)
		out, err := box.Run(ctx, provider.ToolCall{ID: name, Name: name, Arguments: raw}, nil)
		if err != nil {
			t.Fatalf("%s in %q: %v", name, dir, err)
		}
		return out.Text
	}
	if got := run("", "read", map[string]any{"path": "a.txt"}); !strings.Contains(got, "main copy") {
		t.Fatalf("project read = %q", got)
	}
	if got := run(wt, "read", map[string]any{"path": "a.txt"}); !strings.Contains(got, "worktree copy") {
		t.Fatalf("worktree read = %q", got)
	}
	run(wt, "write", map[string]any{"path": "new.txt", "content": "x"})
	if _, err := os.Stat(filepath.Join(wt, "new.txt")); err != nil {
		t.Fatal("write did not land in the worktree")
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("write reached the project folder")
	}
	if got := run(wt, "shell", map[string]any{"command": "pwd", "description": "where"}); !strings.Contains(got, wt) {
		t.Fatalf("shell cwd = %q", got)
	}
	if got := run("", "shell", map[string]any{"command": "pwd", "description": "where"}); !strings.Contains(got, root) {
		t.Fatalf("project shell cwd = %q", got)
	}
}
