package command

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltinsAndLoadDir(t *testing.T) {
	b := Builtins()
	if len(b) != 3 || b[0].Name != "review" || b[1].Name != "init" || b[2].Name != "schedule" {
		t.Fatalf("unexpected builtins: %+v", b)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("---\ndescription: hi\nsubagent: true\n---\nDo $ARGUMENTS"), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.md"), []byte("---\n: [\n---\nx"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.txt"), []byte("x"), 0o644)
	es, ws := LoadDir(dir)
	if len(es) != 1 || es[0].Name != "a" || es[0].Description != "hi" || es[0].Subagent == nil || !*es[0].Subagent || len(ws) != 1 {
		t.Fatalf("got %+v %+v", es, ws)
	}
	if es, ws := LoadDir(filepath.Join(dir, "missing")); len(es) != 0 || len(ws) != 0 {
		t.Fatal("missing dir should be empty")
	}
}
