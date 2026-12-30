package statefiles

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	s.AddHistory("p", "a")
	s.AddHistory("p", "b")
	s.SetFavorites([]string{"m1"})
	s.SetDraft("s1", "hello")
	s.SetSidebarVisible(true)

	r := Open(dir, nil)
	if h := r.History("p"); len(h) != 2 || h[1] != "b" {
		t.Fatalf("history %v", h)
	}
	if f := r.Favorites(); len(f) != 1 || f[0] != "m1" {
		t.Fatalf("favorites %v", f)
	}
	if r.Draft("s1") != "hello" || !r.SidebarVisible() {
		t.Fatal("draft or sidebar not restored")
	}
	m, _ := filepath.Glob(filepath.Join(dir, "tui", "*.tmp"))
	if len(m) != 0 {
		t.Fatalf("leftover temp files %v", m)
	}
}

func TestHistoryCap(t *testing.T) {
	s := Open(t.TempDir(), nil)
	for i := 0; i < 150; i++ {
		s.AddHistory("p", strconv.Itoa(i))
	}
	h := s.History("p")
	if len(h) != HistoryLimit || h[0] != "50" || h[99] != "149" {
		t.Fatalf("len %d first %s", len(h), h[0])
	}
}

func TestUnwritableOneNotice(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	n := 0
	s := Open(blocker, func(string) { n++ }) // tui dir cannot be created under a file
	s.AddHistory("p", "a")
	s.SetDraft("s", "x")
	s.SetSidebarVisible(true)
	if n != 1 {
		t.Fatalf("notices = %d, want 1", n)
	}
	if s.History("p")[0] != "a" || s.Draft("s") != "x" || !s.SidebarVisible() {
		t.Fatal("in-memory state lost")
	}
}

func TestCorruptFileFallsBack(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "tui"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "tui", fileHistory), []byte("{bad"), 0o600)
	n := 0
	s := Open(dir, func(string) { n++ })
	if n != 1 || len(s.History("p")) != 0 {
		t.Fatalf("notices %d", n)
	}
}
