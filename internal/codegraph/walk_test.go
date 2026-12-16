package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"time"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWalkSortedAndIgnored(t *testing.T) {
	root := t.TempDir()
	write(t, root, "b.go", "package b")
	write(t, root, "a/z.go", "package a")
	write(t, root, ".gitignore", "*.log\nbuild/\n")
	write(t, root, "x.log", "x")
	write(t, root, "build/out.go", "x")
	write(t, root, "a/.gitignore", "secret.go\n")
	write(t, root, "a/secret.go", "x")
	write(t, root, "node_modules/m/i.js", "x")

	files, skipped, err := Walk(context.Background(), root)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Path)
	}
	if strings.Join(got, ",") != ".gitignore,a/.gitignore,a/z.go,b.go" {
		t.Fatalf("paths = %v", got)
	}
	if len(files[3].SHA256) != 64 {
		t.Fatalf("sha = %q", files[3].SHA256)
	}
}

func TestWalkCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Walk(ctx, t.TempDir()); err == nil {
		t.Fatal("want error")
	}
}

func TestRepoIDIndependentOfContent(t *testing.T) {
	root := t.TempDir()
	a, err := RepoID(root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "f.go", "x")
	b, _ := RepoID(root)
	if a != b || len(a) != 16 {
		t.Fatalf("%q %q", a, b)
	}
}

func TestRevisionKinds(t *testing.T) {
	root := t.TempDir()
	write(t, root, "f.go", "package f")
	files, _, _ := Walk(context.Background(), root)
	rev, err := Revision(root, files)
	if err != nil || !strings.HasPrefix(rev, "worktree-") {
		t.Fatalf("rev=%q err=%v", rev, err)
	}

	repo, err := git.PlainInit(root, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	if _, err := wt.Add("f.go"); err != nil {
		t.Fatal(err)
	}
	h, err := wt.Commit("c", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@e", When: time.Unix(0, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	files, _, _ = Walk(context.Background(), root)
	rev, err = Revision(root, files)
	if err != nil || rev != h.String() {
		t.Fatalf("clean rev=%q want %s err=%v", rev, h, err)
	}

	write(t, root, "f.go", "package f // changed")
	files, _, _ = Walk(context.Background(), root)
	rev, err = Revision(root, files)
	if err != nil || !strings.HasPrefix(rev, "HEAD+dirty-") || len(rev) != len("HEAD+dirty-")+12 {
		t.Fatalf("dirty rev=%q err=%v", rev, err)
	}
}
