package statefiles

import (
	"os"
	"path/filepath"
	"testing"
)

type layoutT struct {
	Width int `json:"width"`
}

func TestNamedRoundTripAndSameInstance(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	n := s.Named("layout")
	var v layoutT
	if n.Load(&v) {
		t.Fatal("a missing file is not a value")
	}
	if err := n.Save(layoutT{Width: 40}); err != nil {
		t.Fatal(err)
	}
	if s.Named("layout") != n {
		t.Fatal("same name gives the same file")
	}
	b, err := os.ReadFile(filepath.Join(dir, "tui", "layout.json"))
	if err != nil || string(b) != `{"width":40}` {
		t.Fatalf("file %q %v", b, err)
	}
	// A new store reads it back.
	var w layoutT
	if !Open(dir, nil).Named("layout").Load(&w) || w.Width != 40 {
		t.Fatalf("reload %+v", w)
	}
}

func TestNamedMemoryStore(t *testing.T) {
	n := NewMemory().Named("frecency")
	if n.Path() != "" {
		t.Fatal("no path")
	}
	_ = n.Save([]string{"a"})
	var got []string
	if !n.Load(&got) || len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func TestNamedFallsBackToMemoryOnUnwritableDirAndNoticesOnce(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "tui")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil { // a file where the directory should be
		t.Fatal(err)
	}
	notices := 0
	s := Open(dir, func(string) { notices++ })
	n := s.Named("layout")
	_ = n.Save(layoutT{Width: 30})
	_ = n.Save(layoutT{Width: 31})
	var v layoutT
	if !n.Load(&v) || v.Width != 31 || notices != 1 {
		t.Fatalf("v=%+v notices=%d", v, notices)
	}
}

func TestNamedCorruptFileNoticesAndKeepsValue(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "tui"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "tui", "layout.json"), []byte("{nope"), 0o600)
	notices := 0
	s := Open(dir, func(string) { notices++ })
	v := layoutT{Width: 7}
	if s.Named("layout").Load(&v) || v.Width != 7 || notices != 1 {
		t.Fatalf("v=%+v notices=%d", v, notices)
	}
}

func TestNamedRejectsUnsafeNames(t *testing.T) {
	for _, n := range []string{"", "../x", "a/b", "A", ".hidden", "a.b"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("name %q must panic", n)
				}
			}()
			NewMemory().Named(n)
		}()
	}
}
