package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (Toolset, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "src"), 0o755))
	must(os.WriteFile(filepath.Join(root, "src", "a.go"), []byte("package a\nfunc Foo() {}\nvar x = 1\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".env"), []byte("A=b\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "server.pem"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(base, "outside.txt"), []byte("OUTSIDE_SECRET_TEXT"), 0o644))
	must(os.Symlink(filepath.Join(base, "outside.txt"), filepath.Join(root, "link.txt")))
	must(os.Symlink(base, filepath.Join(root, "dirlink")))
	ts, err := NewToolset(root)
	must(err)
	return ts, base
}

func TestReadLines(t *testing.T) {
	ts, _ := setup(t)
	r, err := ts.ReadLines("src/a.go", 2, 3)
	if err != nil || r.Error != "" || !strings.Contains(r.Content, "2: func Foo() {}") || strings.Contains(r.Content, "package a") {
		t.Fatalf("got %+v %v", r, err)
	}
	if r, _ := ts.ReadLines("src/a.go", 0, 1); r.Error == "" {
		t.Fatal("expected invalid range")
	}
}

func TestRefusals(t *testing.T) {
	ts, base := setup(t)
	for _, p := range []string{"../outside.txt", filepath.Join(base, "outside.txt"), "link.txt", "dirlink/outside.txt", ".env", "server.pem", "missing.go"} {
		r, err := ts.ReadLines(p, 1, 5)
		if err != nil || r.Error != ErrPathRefused || r.Content != "" {
			t.Errorf("%s: got %+v %v", p, r, err)
		}
	}
	for _, p := range []string{"..", "dirlink"} {
		if r, _ := ts.ListDir(p); r.Error != ErrPathRefused || r.Content != "" {
			t.Errorf("ListDir %s: got %+v", p, r)
		}
	}
}

func TestGrepStaysInside(t *testing.T) {
	ts, _ := setup(t)
	r, _ := ts.Grep("Foo", 10)
	if !strings.Contains(r.Content, "src/a.go:2:") {
		t.Fatalf("got %+v", r)
	}
	if r, _ := ts.Grep("OUTSIDE_SECRET_TEXT|A=b", 10); r.Content != "" {
		t.Fatalf("leaked: %+v", r)
	}
	if r, _ := ts.Grep("(", 10); r.Error == "" {
		t.Fatal("expected invalid pattern error")
	}
}

func TestListDirFiltersCredentials(t *testing.T) {
	ts, _ := setup(t)
	r, _ := ts.ListDir(".")
	if strings.Contains(r.Content, ".env") || strings.Contains(r.Content, ".pem") || !strings.Contains(r.Content, "src/") {
		t.Fatalf("got %q", r.Content)
	}
}

func TestTruncation(t *testing.T) {
	ts, _ := setup(t)
	p := filepath.Join(ts.root, "big.txt")
	if err := os.WriteFile(p, []byte(strings.Repeat("line of text\n", 3000)), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _ := ts.ReadLines("big.txt", 1, 3000)
	if len(r.Content) > MaxResultBytes || !r.Truncated {
		t.Fatalf("len %d truncated %v", len(r.Content), r.Truncated)
	}
	g, _ := ts.Grep("line", 1000)
	if len(g.Content) > MaxResultBytes {
		t.Fatalf("grep len %d", len(g.Content))
	}
}
