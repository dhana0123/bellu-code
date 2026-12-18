package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

// userRepo makes a real git work tree with one commit.
func userRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "u@example.com"},
		{"config", "user.name", "u"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write(t, root, "a.txt", "one\n")
	write(t, root, ".gitignore", "ignored.log\n")
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return root
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

// treeHash hashes every file under dir (paths and bytes).
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	var paths []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	sort.Strings(paths)
	for _, p := range paths {
		b, _ := os.ReadFile(p)
		h.Write([]byte(p))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func openStore(t *testing.T, root string) *Store {
	t.Helper()
	s, err := Open(context.Background(), Options{DataDir: filepath.Join(t.TempDir(), "snap"), Root: root, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCaptureDiffRestore(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	root := userRepo(t)
	before := treeHash(t, filepath.Join(root, ".git"))
	s := openStore(t, root)
	if s.Mode() != ModeGit {
		t.Fatalf("mode = %s", s.Mode())
	}
	start, err := s.Capture(ctx)
	if err != nil || start == "" {
		t.Fatalf("capture: %q %v", start, err)
	}
	write(t, root, "a.txt", "one\ntwo\n")
	write(t, root, "dir/new.txt", "new\n")
	write(t, root, "ignored.log", "noise\n")
	if err := os.Remove(filepath.Join(root, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	end, err := s.Capture(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := s.Changed(ctx, start, end)
	if err != nil {
		t.Fatal(err)
	}
	// Removing .gitignore makes ignored.log visible; it is a new file then.
	want := []string{".gitignore", "a.txt", "dir/new.txt", "ignored.log"}
	if !reflect.DeepEqual(changed, want) {
		t.Fatalf("changed = %q", changed)
	}
	diff, err := s.Diff(ctx, start, end, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileChange{}
	for _, fc := range diff {
		got[fc.Path] = fc
	}
	if a := got["a.txt"]; a.Status != "modified" || a.Additions != 1 || a.Deletions != 0 || !strings.Contains(a.Patch, "+two") {
		t.Fatalf("a.txt = %+v", a)
	}
	if got["dir/new.txt"].Status != "added" || got[".gitignore"].Status != "deleted" {
		t.Fatalf("diff = %+v", diff)
	}
	// Restore every changed path to the start snapshot.
	files := map[string]ID{}
	for _, p := range changed {
		files[p] = start
	}
	if err := s.Restore(ctx, files); err != nil {
		t.Fatal(err)
	}
	if read(t, root, "a.txt") != "one\n" || read(t, root, "dir/new.txt") != "<missing>" || read(t, root, ".gitignore") != "ignored.log\n" {
		t.Fatalf("after restore: a=%q new=%q ignore=%q", read(t, root, "a.txt"), read(t, root, "dir/new.txt"), read(t, root, ".gitignore"))
	}
	if err := s.Pack(ctx); err != nil {
		t.Fatal(err)
	}
	if after := treeHash(t, filepath.Join(root, ".git")); after != before {
		t.Fatal("the user's .git directory changed")
	}
}

func TestLargeUntrackedFileSkipped(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	root := userRepo(t)
	s := openStore(t, root)
	start, _ := s.Capture(ctx)
	write(t, root, "big.bin", strings.Repeat("x", MaxUntrackedBytes+1))
	write(t, root, "small.txt", "ok\n")
	end, err := s.Capture(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changed, _ := s.Changed(ctx, start, end)
	if !reflect.DeepEqual(changed, []string{"small.txt"}) {
		t.Fatalf("changed = %q", changed)
	}
}

func TestNonGitFolderIsDisabled(t *testing.T) {
	needGit(t)
	s := openStore(t, t.TempDir())
	if s.Mode() != ModeDisabled {
		t.Fatalf("mode = %s", s.Mode())
	}
	if id, err := s.Capture(context.Background()); id != "" || err != nil {
		t.Fatalf("capture = %q %v", id, err)
	}
}

func TestShadowRepoInsideProjectIsRefused(t *testing.T) {
	needGit(t)
	root := userRepo(t)
	if _, err := Open(context.Background(), Options{DataDir: filepath.Join(root, ".snap"), Root: root, Enabled: true}); err == nil {
		t.Fatal("a shadow repository inside the project must be refused")
	}
}

func TestDisabledByOption(t *testing.T) {
	s, err := Open(context.Background(), Options{DataDir: t.TempDir(), Root: t.TempDir(), Enabled: false})
	if err != nil || s.Mode() != ModeDisabled {
		t.Fatalf("store = %v %v", s.Mode(), err)
	}
}

func TestRestoreRefusesPathsOutsideProject(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	root := userRepo(t)
	s := openStore(t, root)
	id, _ := s.Capture(ctx)
	if err := s.Restore(ctx, map[string]ID{"../escape.txt": id}); err == nil {
		t.Fatal("restore outside the project must fail")
	}
}

func TestPackKeepsEverySnapshot(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	root := userRepo(t)
	s := openStore(t, root)
	var ids []ID
	for i := 0; i < 4; i++ {
		write(t, root, "a.txt", strings.Repeat("v", i+1)+"\n")
		id, err := s.Capture(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		// Pack twice along the way, so earlier packs get merged and removed.
		if i%2 == 1 {
			if err := s.pack(ctx, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	packs, _ := filepath.Glob(filepath.Join(s.g.gitDir, "objects", "pack", "pack-*.pack"))
	if len(packs) != 1 {
		t.Fatalf("packs = %d, want them merged into 1", len(packs))
	}
	// No snapshot tree was lost: every pair still diffs, every file restores.
	for i := 1; i < len(ids); i++ {
		if ch, err := s.Changed(ctx, ids[0], ids[i]); err != nil || len(ch) != 1 {
			t.Fatalf("changed %d = %q %v", i, ch, err)
		}
	}
	if err := s.Restore(ctx, map[string]ID{"a.txt": ids[0]}); err != nil || read(t, root, "a.txt") != "v\n" {
		t.Fatalf("restore oldest: %v %q", err, read(t, root, "a.txt"))
	}
}
