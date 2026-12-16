package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ftSetup(t *testing.T) (string, *Paths) {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	p, err := NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return root, p
}

func ftRun(t *testing.T, tl Tool, in map[string]any) Result {
	t.Helper()
	b, _ := json.Marshal(in)
	res, err := Invoke(context.Background(), tl, Call{Input: b})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func ftWrite(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileToolsReadWriteEdit(t *testing.T) {
	root, p := ftSetup(t)
	res := ftRun(t, NewWrite(p), map[string]any{"path": "a/b.txt", "content": "one\r\ntwo\r\nthree\r\n"})
	if res.IsError || !strings.HasPrefix(res.Text, "Created file successfully") {
		t.Fatalf("write: %+v", res)
	}
	res = ftRun(t, NewRead(p), map[string]any{"path": "a/b.txt"})
	if res.Text != "Read file a/b.txt, lines 1-3\n1: one\n2: two\n3: three" {
		t.Fatalf("read: %q", res.Text)
	}
	res = ftRun(t, NewRead(p), map[string]any{"path": "a/b.txt", "offset": 9})
	if !strings.Contains(res.Text, "offset 9 is past the end") {
		t.Fatalf("past end: %q", res.Text)
	}
	// LF oldString against a CRLF file keeps CRLF.
	res = ftRun(t, NewEdit(p), map[string]any{"path": "a/b.txt", "oldString": "one\ntwo", "newString": "uno\ndos"})
	if res.IsError {
		t.Fatalf("edit: %+v", res)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a/b.txt"))
	if string(got) != "uno\r\ndos\r\nthree\r\n" {
		t.Fatalf("content %q", got)
	}
	res = ftRun(t, NewEdit(p), map[string]any{"path": "a/b.txt", "oldString": "zzz", "newString": "y"})
	if !res.IsError || !strings.Contains(res.Text, "Could not find oldString") {
		t.Fatalf("miss: %+v", res)
	}
	ftWrite(t, filepath.Join(root, "dup.txt"), "x\nx\n")
	res = ftRun(t, NewEdit(p), map[string]any{"path": "dup.txt", "oldString": "x", "newString": "y"})
	if !res.IsError || !strings.Contains(res.Text, "Found 2 matches") {
		t.Fatalf("dup: %+v", res)
	}
	// Typographic quotes in oldString match plain quotes in the file.
	ftWrite(t, filepath.Join(root, "q.txt"), "say \"hi\"\n")
	res = ftRun(t, NewEdit(p), map[string]any{"path": "q.txt", "oldString": "say “hi”", "newString": "bye"})
	if res.IsError {
		t.Fatalf("unicode: %+v", res)
	}
	res = ftRun(t, NewRead(p), map[string]any{"path": "missing.txt"})
	if !res.IsError || !strings.HasPrefix(res.Text, "File not found: missing.txt") {
		t.Fatalf("missing: %+v", res)
	}
	res = ftRun(t, NewRead(p), map[string]any{"path": "."})
	if !strings.HasPrefix(res.Text, "Read directory .") {
		t.Fatalf("dir: %q", res.Text)
	}
}

func TestFileToolsPatch(t *testing.T) {
	root, p := ftSetup(t)
	ftWrite(t, filepath.Join(root, "src/app.py"), "def greet():\n    print(\"Hi\")\n")
	ftWrite(t, filepath.Join(root, "old.txt"), "x\n")
	patch := "*** Begin Patch\n*** Add File: hello.txt\n+Hello\n*** Update File: src/app.py\n*** Move to: src/main.py\n@@ def greet():\n-    print(\"Hi\")\n+    print(\"Hello\")\n*** Delete File: old.txt\n*** End Patch"
	res := ftRun(t, NewPatch(p), map[string]any{"patchText": patch})
	if res.IsError {
		t.Fatalf("patch: %+v", res)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "src/main.py")); string(got) != "def greet():\n    print(\"Hello\")\n" {
		t.Fatalf("main.py %q", got)
	}
	for _, gone := range []string{"src/app.py", "old.txt"} {
		if _, err := os.Stat(filepath.Join(root, gone)); err == nil {
			t.Fatalf("%s still exists", gone)
		}
	}
	// A conflicting hunk fails before any file changes.
	bad := "*** Begin Patch\n*** Add File: new.txt\n+n\n*** Update File: hello.txt\n-nope\n+yes\n*** End Patch"
	res = ftRun(t, NewPatch(p), map[string]any{"patchText": bad})
	if !res.IsError || !strings.Contains(res.Text, "Failed to find expected lines") {
		t.Fatalf("conflict: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err == nil {
		t.Fatal("new.txt written despite failed patch")
	}
	res = ftRun(t, NewPatch(p), map[string]any{"patchText": "nonsense"})
	if !res.IsError || !strings.Contains(res.Text, "*** Begin Patch") {
		t.Fatalf("boundary: %+v", res)
	}
}

func TestFileToolsSearch(t *testing.T) {
	root, p := ftSetup(t)
	ftWrite(t, filepath.Join(root, ".gitignore"), "ignored/\n*.log\n")
	ftWrite(t, filepath.Join(root, "src/a.go"), "package a\n// needle\n")
	ftWrite(t, filepath.Join(root, "src/deep/b.go"), "needle again\n")
	ftWrite(t, filepath.Join(root, "ignored/c.go"), "needle\n")
	ftWrite(t, filepath.Join(root, "x.log"), "needle\n")
	ftWrite(t, filepath.Join(root, ".hidden/h.go"), "needle\n")

	res := ftRun(t, NewGrep(p), map[string]any{"pattern": "needle"})
	if res.IsError || strings.Contains(res.Text, "ignored") || strings.Contains(res.Text, "x.log") {
		t.Fatalf("grep ignore: %+v", res)
	}
	if !strings.Contains(res.Text, "Found 3 matches") || !strings.Contains(res.Text, "  Line 2: // needle") {
		t.Fatalf("grep: %q", res.Text)
	}
	res = ftRun(t, NewGrep(p), map[string]any{"pattern": "NEEDLE", "caseSensitive": false, "include": "*.go", "path": "src", "limit": 1})
	if !strings.Contains(res.Text, "Found 1 matches") || !strings.Contains(res.Text, "truncated") {
		t.Fatalf("grep limit: %q", res.Text)
	}
	res = ftRun(t, NewGrep(p), map[string]any{"pattern": "("})
	if !res.IsError || !strings.HasPrefix(res.Text, "Invalid regex pattern") {
		t.Fatalf("bad regex: %+v", res)
	}
	res = ftRun(t, NewGrep(p), map[string]any{"pattern": "(", "literal": true})
	if !strings.Contains(res.Text, "No matches found") {
		t.Fatalf("literal: %+v", res)
	}

	res = ftRun(t, NewGlob(p), map[string]any{"pattern": "**/*.go"})
	want := filepath.Join(root, "src/a.go") + "\n" + filepath.Join(root, "src/deep/b.go")
	if res.Text != want {
		t.Fatalf("glob: %q want %q", res.Text, want)
	}
	res = ftRun(t, NewGlob(p), map[string]any{"pattern": "*.go", "hidden": true})
	if !strings.Contains(res.Text, ".hidden/h.go") || strings.Contains(res.Text, "ignored") {
		t.Fatalf("glob hidden: %q", res.Text)
	}
	res = ftRun(t, NewGlob(p), map[string]any{"pattern": "*", "path": "nope"})
	if !res.IsError || res.Text != "Search path does not exist: nope" {
		t.Fatalf("glob missing: %+v", res)
	}

	res = ftRun(t, NewList(p), map[string]any{"depth": 1})
	if res.Text != "Listed ., 1 entries\nsrc/" {
		t.Fatalf("list: %q", res.Text)
	}
}

func TestFileToolTargets(t *testing.T) {
	root, p := ftSetup(t)
	tg, err := NewRead(p).Target(json.RawMessage(`{"path":"../outside.txt"}`))
	if err != nil || !tg.Outside || tg.Kind != TargetPath {
		t.Fatalf("target %+v %v", tg, err)
	}
	tg, _ = NewGrep(p).Target(json.RawMessage(`{"pattern":"x"}`))
	if tg.Outside || tg.Value != root {
		t.Fatalf("grep target %+v", tg)
	}
}
