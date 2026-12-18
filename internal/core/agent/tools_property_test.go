package agent_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// Feature: bellu-codemode-worktree-background, Property 5: A session directory override redirects every consumer consistently
//
// **Validates: Requirements 5.2, 5.3**
func TestProperty5DirectoryOverrideIsConsistent(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	wt, _ := filepath.EvalSymlinks(t.TempDir())
	paths, err := tool.NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, tool.NewRead(paths), tool.NewWrite(paths), tool.NewShell(paths), tool.NewGlob(paths), tool.NewList(paths))
	box.PathsFor = func(dir string) (*tool.Paths, error) { return paths.In(dir) }
	rapid.Check(t, func(rt *rapid.T) {
		dir := rapid.SampledFrom([]string{"", wt}).Draw(rt, "directory")
		want, other := root, wt
		if dir == wt {
			want, other = wt, root
		}
		name := rapid.StringMatching(`[a-z]{3,10}`).Draw(rt, "name") + ".txt"
		content := rapid.StringMatching(`[a-zA-Z0-9]{1,30}`).Draw(rt, "content")
		ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "s", Directory: dir})
		run := func(name string, args map[string]any) string {
			raw, _ := json.Marshal(args)
			out, err := box.Run(ctx, provider.ToolCall{ID: name, Name: name, Arguments: raw}, nil)
			if err != nil {
				rt.Fatalf("%s in %q: %v", name, dir, err)
			}
			return out.Text
		}
		_ = os.Remove(filepath.Join(root, name))
		_ = os.Remove(filepath.Join(wt, name))
		run("write", map[string]any{"path": name, "content": content})
		if b, err := os.ReadFile(filepath.Join(want, name)); err != nil || string(b) != content {
			rt.Fatalf("write did not land in %s: %v", want, err)
		}
		if _, err := os.Stat(filepath.Join(other, name)); !os.IsNotExist(err) {
			rt.Fatalf("write reached %s", other)
		}
		if got := run("read", map[string]any{"path": name}); !strings.Contains(got, content) {
			rt.Fatalf("read = %q", got)
		}
		if got := run("glob", map[string]any{"pattern": "*.txt"}); !strings.Contains(got, name) {
			rt.Fatalf("glob = %q", got)
		}
		if got := run("list", map[string]any{}); !strings.Contains(got, name) {
			rt.Fatalf("list = %q", got)
		}
		if got := run("shell", map[string]any{"command": "pwd && cat " + name, "description": "where"}); !strings.Contains(got, want) || !strings.Contains(got, content) {
			rt.Fatalf("shell = %q", got)
		}
	})
}
