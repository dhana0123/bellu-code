package httpapi

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileGet(e *env, id, path string) (int, SessionFile) {
	rec := e.do("GET", "/api/session/"+id+"/file?path="+url.QueryEscape(path), "")
	if rec.Code != 200 {
		return rec.Code, SessionFile{}
	}
	return rec.Code, decode[SessionFile](e.t, rec)
}

func TestSessionFile(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(e.dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", []byte("hello\n"))
	write("big.txt", []byte(strings.Repeat("x", 1<<20+5)))
	write("exact.txt", []byte(strings.Repeat("y", 1<<20)))
	write("bin.dat", append([]byte("ab\x00cd"), []byte(strings.Repeat("z", 100))...))
	write("late.dat", append([]byte(strings.Repeat("q", 8192)), 0))

	if code, f := fileGet(e, s.ID, "a.txt"); code != 200 || f.Content != "hello\n" || f.Size != 6 || f.Truncated || f.Binary {
		t.Fatalf("relative read: %d %+v", code, f)
	}
	if code, f := fileGet(e, s.ID, filepath.Join(e.dir, "a.txt")); code != 200 || f.Content != "hello\n" {
		t.Fatalf("absolute read: %d %+v", code, f)
	}
	if code, f := fileGet(e, s.ID, "big.txt"); code != 200 || !f.Truncated || len(f.Content) != 1<<20 || f.Size != 1<<20+5 {
		t.Fatalf("truncation: %d size=%d len=%d trunc=%v", code, f.Size, len(f.Content), f.Truncated)
	}
	if code, f := fileGet(e, s.ID, "exact.txt"); code != 200 || f.Truncated || len(f.Content) != 1<<20 {
		t.Fatalf("exact limit: %d trunc=%v", code, f.Truncated)
	}
	if code, f := fileGet(e, s.ID, "bin.dat"); code != 200 || !f.Binary || f.Content != "" {
		t.Fatalf("binary: %d %+v", code, f)
	}
	if code, f := fileGet(e, s.ID, "late.dat"); code != 200 || f.Binary {
		t.Fatalf("NUL after 8KiB must not be binary: %d binary=%v", code, f.Binary)
	}
	if code, _ := fileGet(e, s.ID, "missing.txt"); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	if code, _ := fileGet(e, s.ID, "."); code != 404 {
		t.Fatalf("directory: %d", code)
	}
	if rec := e.do("GET", "/api/session/"+s.ID+"/file", ""); rec.Code != 400 {
		t.Fatalf("no path: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/session/ses_nope/file?path=a.txt", ""); rec.Code != 404 {
		t.Fatalf("unknown session: %d", rec.Code)
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(outside, "secret"), "../" + filepath.Base(outside) + "/secret", "link/secret", "/etc/passwd"} {
		if code, _ := fileGet(e, s.ID, p); code != 403 {
			t.Fatalf("%q: %d, want 403", p, code)
		}
	}
}

func TestSessionFileHonoursDirectoryOverride(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "w.txt"), []byte("w"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.core.d.Store.SetSessionDirectory(context.Background(), s.ID, other); err != nil {
		t.Fatal(err)
	}
	if code, f := fileGet(e, s.ID, "w.txt"); code != 200 || f.Content != "w" {
		t.Fatalf("override: %d %+v", code, f)
	}
}
