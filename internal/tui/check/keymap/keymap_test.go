package keymap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../../../.."

func TestRealReferencePasses(t *testing.T) {
	fails, err := Check(repoRoot)
	if err != nil || len(fails) != 0 {
		t.Fatalf("err=%v fails=%v", err, fails)
	}
}

func TestDriftAndMissingAreReported(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, RefPath))
	if err != nil {
		t.Fatal(err)
	}
	var ref Ref
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	ref.Actions[0].Reference = []string{"ctrl+alt+q"} // differs, no deviation id
	ref.Actions = append(ref.Actions[:2], ref.Actions[3:]...)
	dir := t.TempDir()
	out := filepath.Join(dir, RefPath)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ref)
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	fails, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(fails, "\n")
	if !strings.Contains(all, "no deviation id") || !strings.Contains(all, "has no entry") {
		t.Fatalf("missing reports: %s", all)
	}
}
