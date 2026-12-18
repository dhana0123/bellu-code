//go:build unix

package agent_test

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/format"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// TestToolboxFormatsChangedFiles checks that write, edit and patch run the
// formatter on each file they changed (not on deleted ones, not on reads),
// and that the tool result text does not depend on the formatter's outcome.
func TestToolboxFormatsChangedFiles(t *testing.T) {
	for _, exit := range []string{"0", "1"} {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		calls := filepath.Join(t.TempDir(), "calls")
		exe := filepath.Join(t.TempDir(), "fmt")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\necho \"$1\" >> "+calls+"\nexit "+exit+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "old.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths, err := tool.NewPaths(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		f := format.Formatter{Name: "f", Command: []string{exe, format.FileToken}, Extensions: []string{".txt"}}
		runner := &format.Runner{Root: root, List: func() []format.Formatter { return []format.Formatter{f} }, Logger: log.New(io.Discard, "", 0)}
		pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
		box := agent.NewToolbox(pm, tool.NewWrite(paths), tool.NewEdit(paths), tool.NewPatch(paths), tool.NewRead(paths))
		box.Format = func() *format.Runner { return runner }

		run := func(name string, args map[string]any) string {
			raw, _ := json.Marshal(args)
			out, err := box.Run(context.Background(), provider.ToolCall{ID: name, Name: name, Arguments: raw}, nil)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return out.Text
		}
		texts := []string{
			run("write", map[string]any{"path": "a.txt", "content": "a\n"}),
			run("edit", map[string]any{"path": "a.txt", "oldString": "a", "newString": "b"}),
			run("patch", map[string]any{"patchText": "*** Begin Patch\n*** Add File: c.txt\n+c\n*** Delete File: old.txt\n*** End Patch"}),
			run("read", map[string]any{"path": "a.txt"}),
		}
		got, _ := os.ReadFile(calls)
		a, c := filepath.Join(root, "a.txt"), filepath.Join(root, "c.txt")
		if want := a + "\n" + a + "\n" + c + "\n"; string(got) != want {
			t.Fatalf("exit %s: formatted %q, want %q", exit, got, want)
		}
		if !strings.HasPrefix(texts[0], "Created file successfully") || !strings.HasPrefix(texts[1], "Edited a.txt") ||
			!strings.Contains(texts[2], "A c.txt") {
			t.Fatalf("exit %s: results changed: %q", exit, texts)
		}
	}
}

// TestToolboxWithoutFormatRunsNothing checks that a nil runner, which serve
// returns while the formatters key is off, formats nothing.
func TestToolboxWithoutFormatRunsNothing(t *testing.T) {
	root := t.TempDir()
	paths, err := tool.NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, tool.NewWrite(paths))
	box.Format = func() *format.Runner { return nil }
	out, err := box.Run(context.Background(), provider.ToolCall{ID: "w", Name: "write", Arguments: []byte(`{"path":"a.txt","content":"a"}`)}, nil)
	if err != nil || !strings.HasPrefix(out.Text, "Created file") {
		t.Fatalf("%q %v", out.Text, err)
	}
}
