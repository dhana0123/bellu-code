package migrate

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
)

// onceUpstreamConfigName returns the legacy config file name that maps to bellu.json.
func onceUpstreamConfigName() string {
	for k, v := range legacynames.ConfigFiles() {
		if v == "bellu.json" && !strings.HasPrefix(k, "bellucode") {
			return k
		}
	}
	return ""
}

// onceSnapshot reads every regular file under root into a path -> content map.
func onceSnapshot(t *rapid.T, root string) map[string]string {
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			snap[rel] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snap
}

func onceTemp(t *rapid.T) string {
	d, err := os.MkdirTemp("", "once-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func onceWrite(t *rapid.T, path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Feature: bellu-code-clean-rebuild, Property 45: Migration runs once
// **Validates: Requirements 19.11**
func TestPropertyMigrationRunsOnce(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		root, state := onceTemp(t), onceTemp(t)
		legacy := filepath.Join(root, legacynames.LegacyProjectDirs()[0])

		// Random legacy tree: a config file plus ordinary files at varied depths.
		model := rapid.StringMatching(`[a-z]{1,8}/[a-z0-9-]{1,8}`).Draw(t, "model")
		onceWrite(t, filepath.Join(legacy, onceUpstreamConfigName()), `{"model":"`+model+`"}`)
		names := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,6}(/[a-z]{1,6})?\.md`), 0, 5,
			func(s string) string { return s }).Draw(t, "files")
		for _, n := range names {
			// A name that is also a directory prefix of another is skipped by the write error path.
			content := rapid.StringMatching(`[ -~]{0,20}`).Draw(t, "content")
			if os.MkdirAll(filepath.Dir(filepath.Join(legacy, n)), 0o755) != nil {
				continue
			}
			_ = os.WriteFile(filepath.Join(legacy, n), []byte(content), 0o644)
		}
		legacyBefore := onceSnapshot(t, legacy)

		o := Options{StateDir: state}
		first := MigrateProject(root, o)
		if first.Status != StatusMigrated {
			t.Fatalf("first run: status %s err %v", first.Status, first.Err)
		}
		target := first.Target
		afterFirst := onceSnapshot(t, target)

		// Running again without edits changes nothing.
		second := MigrateProject(root, o)
		if second.Status != StatusAlreadyDone {
			t.Fatalf("second run: status %s, want already-done", second.Status)
		}
		if got := onceSnapshot(t, target); !reflect.DeepEqual(got, afterFirst) {
			t.Fatalf("second run changed the Bellu folder:\n%v\nvs\n%v", got, afterFirst)
		}

		// Edits to the Bellu config between runs survive any later run, even
		// when the Bellu folder entries are removed or the legacy tree changes.
		edited := map[string]string{}
		cfg := filepath.Join(target, "bellu.json")
		editedCfg := `{"model":"user/edited"}`
		onceWrite(t, cfg, editedCfg)
		edited["bellu.json"] = editedCfg
		extra := rapid.StringMatching(`[ -~]{0,20}`).Draw(t, "extra")
		onceWrite(t, filepath.Join(target, "added-by-user.txt"), extra)
		edited["added-by-user.txt"] = extra
		if len(names) > 0 && rapid.Bool().Draw(t, "deleteOne") {
			if os.Remove(filepath.Join(target, names[0])) == nil {
				delete(afterFirst, names[0])
			}
		}
		// The legacy tree may also change; a finished location is not revisited.
		onceWrite(t, filepath.Join(legacy, "late.md"), "late")

		third := MigrateProject(root, o)
		if third.Status != StatusAlreadyDone {
			t.Fatalf("third run: status %s, want already-done", third.Status)
		}
		want := map[string]string{}
		for k, v := range afterFirst {
			want[k] = v
		}
		for k, v := range edited {
			want[k] = v
		}
		if got := onceSnapshot(t, target); !reflect.DeepEqual(got, want) {
			t.Fatalf("edits not kept:\n got %v\nwant %v", got, want)
		}

		// The legacy tree is never written by the migrator (apart from our own late file).
		delete(legacyBefore, "late.md")
		after := onceSnapshot(t, legacy)
		delete(after, "late.md")
		if !reflect.DeepEqual(after, legacyBefore) {
			t.Fatalf("legacy tree changed")
		}
	})
}
