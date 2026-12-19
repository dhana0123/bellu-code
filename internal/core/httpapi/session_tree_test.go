package httpapi

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionTree(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	for _, d := range []string{"src/inner", ".git/objects", "Docs"} {
		if err := os.MkdirAll(filepath.Join(e.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"b.txt", "A.md", ".env", "src/main.go"} {
		if err := os.WriteFile(filepath.Join(e.dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	get := func(p string) (int, SessionTree) {
		rec := e.do("GET", "/api/session/"+s.ID+"/tree?path="+url.QueryEscape(p), "")
		if rec.Code != 200 {
			return rec.Code, SessionTree{}
		}
		return rec.Code, decode[SessionTree](t, rec)
	}
	code, root := get("")
	if code != 200 {
		t.Fatalf("root: %d", code)
	}
	var names []string
	for _, en := range root.Entries {
		names = append(names, en.Name)
	}
	want := []string{"Docs", "src", ".env", "A.md", "b.txt"}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	if have[".git"] {
		t.Fatalf(".git listed: %v", names)
	}
	// Other entries (config files of the test env) may exist; check the relative order of ours.
	idx := func(n string) int {
		for i, x := range names {
			if x == n {
				return i
			}
		}
		return -1
	}
	for i := 1; i < len(want); i++ {
		if idx(want[i-1]) < 0 || idx(want[i-1]) > idx(want[i]) {
			t.Fatalf("order %v, want %v as a subsequence", names, want)
		}
	}
	code, sub := get("src")
	if code != 200 || sub.Path != "src" || len(sub.Entries) != 2 || sub.Entries[0].Path != "src/inner" || !sub.Entries[0].Dir || sub.Entries[1].Path != "src/main.go" {
		t.Fatalf("src: %d %+v", code, sub)
	}
	if code, _ := get("nope"); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	if code, _ := get("b.txt"); code != 404 {
		t.Fatalf("file as folder: %d", code)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(e.dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"..", "link", outside, "/etc"} {
		if code, _ := get(p); code != 403 {
			t.Fatalf("%q: %d, want 403", p, code)
		}
	}
}
