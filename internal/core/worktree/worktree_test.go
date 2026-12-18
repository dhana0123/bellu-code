package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func repo(t *testing.T) *Manager {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, root, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "init")
	data, _ := filepath.EvalSymlinks(t.TempDir())
	return &Manager{Root: root, Dir: filepath.Join(data, "worktree", "prj_1")}
}

func TestCreateListRemove(t *testing.T) {
	ctx := context.Background()
	m := repo(t)
	w, err := m.Create(ctx, "feature/login")
	if err != nil {
		t.Fatal(err)
	}
	if w.Branch != "feature/login" || filepath.Dir(w.Directory) != m.Dir || filepath.Base(w.Directory) != "feature-login" {
		t.Fatalf("info = %+v", w)
	}
	if _, err := os.Stat(filepath.Join(w.Directory, "a.txt")); err != nil {
		t.Fatalf("worktree not checked out: %v", err)
	}
	// The project folder keeps its branch.
	if b := gitIn(t, m.Root, "rev-parse", "--abbrev-ref", "HEAD"); b != "main" {
		t.Fatalf("main branch = %s", b)
	}
	list, err := m.List(ctx)
	if err != nil || len(list) != 1 || list[0].Directory != w.Directory {
		t.Fatalf("list = %+v %v", list, err)
	}
	if err := m.Remove(ctx, w.Directory, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Directory); !os.IsNotExist(err) {
		t.Fatal("folder kept")
	}
	if list, _ := m.List(ctx); len(list) != 0 {
		t.Fatalf("list after remove = %+v", list)
	}
	// The branch survives a plain remove and can be checked out again.
	if _, err := m.Create(ctx, "feature/login"); err != nil {
		t.Fatalf("existing branch: %v", err)
	}
}

func TestCreateRefusesCheckedOutBranch(t *testing.T) {
	ctx := context.Background()
	m := repo(t)
	if _, err := m.Create(ctx, "main"); !errors.Is(err, ErrBranchInUse) {
		t.Fatalf("main: %v", err)
	}
	if _, err := m.Create(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "x"); !errors.Is(err, ErrBranchInUse) {
		t.Fatalf("twice: %v", err)
	}
	for _, bad := range []string{"", "a b", "../up", "-x", "a..b", "x.lock"} {
		if _, err := m.Create(ctx, bad); !errors.Is(err, ErrInvalidBranch) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestRemoveRefusesDirtyWithoutForce(t *testing.T) {
	ctx := context.Background()
	m := repo(t)
	w, err := m.Create(ctx, "dirty")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Directory, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(ctx, w.Directory, false); !errors.Is(err, ErrDirty) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Directory, "new.txt")); err != nil {
		t.Fatal("dirty worktree was touched")
	}
	if err := m.Remove(ctx, w.Directory, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(ctx, m.Root, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("main work tree: %v", err)
	}
}

func TestFinishMergeAndDiscard(t *testing.T) {
	ctx := context.Background()
	m := repo(t)
	w, err := m.Create(ctx, "fix")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Directory, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Uncommitted work blocks a merge.
	if err := m.Finish(ctx, w.Directory, true); !errors.Is(err, ErrDirty) {
		t.Fatalf("dirty merge: %v", err)
	}
	gitIn(t, w.Directory, "commit", "-q", "-am", "fix")
	if err := m.Finish(ctx, w.Directory, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(m.Root, "a.txt")); string(b) != "two\n" {
		t.Fatalf("not merged: %q", b)
	}

	w, err = m.Create(ctx, "throwaway")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(w.Directory, "junk.txt"), []byte("x"), 0o644)
	if err := m.Finish(ctx, w.Directory, false); err != nil {
		t.Fatal(err)
	}
	if out := gitIn(t, m.Root, "branch", "--list", "throwaway"); out != "" {
		t.Fatalf("branch kept: %q", out)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "junk.txt")); !os.IsNotExist(err) {
		t.Fatal("discarded file reached the project folder")
	}
}

func TestNotARepo(t *testing.T) {
	m := &Manager{Root: t.TempDir(), Dir: t.TempDir()}
	if _, err := m.List(context.Background()); !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err = %v", err)
	}
}
