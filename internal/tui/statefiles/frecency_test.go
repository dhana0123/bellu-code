package statefiles

import (
	"fmt"
	"testing"
)

func TestTouchFrecencyCapsAndCounts(t *testing.T) {
	var l []FrecencyEntry
	for i := 0; i < MaxFrecencyEntries+50; i++ {
		l = TouchFrecency(l, fmt.Sprintf("/p/%d", i), int64(i))
	}
	if len(l) != MaxFrecencyEntries {
		t.Fatalf("len %d", len(l))
	}
	if l[0].Path != fmt.Sprintf("/p/%d", MaxFrecencyEntries+49) {
		t.Fatalf("newest first expected, got %s", l[0].Path)
	}
	l = TouchFrecency(l, "/p/2000", 5000)
	l = TouchFrecency(l, "/p/2000", 6000)
	if l[0].Path != "/p/2000" || l[0].Frequency != 2 || l[0].LastOpen != 6000 {
		t.Fatalf("got %+v", l[0])
	}
}

func TestFrecencyPersistsInTheStore(t *testing.T) {
	s := NewMemory()
	f := s.Frecency()
	f.Record("/a/b.go", 10)
	f.Record("/a/b.go", 20)
	if e, ok := s.Frecency().Get("/a/b.go"); !ok || e.Frequency != 2 || e.LastOpen != 20 {
		t.Fatalf("got %+v %v", e, ok)
	}
	if _, ok := f.Get("/none"); ok {
		t.Fatal("unexpected entry")
	}
}

func TestFrecencyReloadsFromFile(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	s.Frecency().Record("/x.go", 7)
	s2 := Open(dir, nil)
	if e, ok := s2.Frecency().Get("/x.go"); !ok || e.Frequency != 1 {
		t.Fatalf("reload: %+v %v", e, ok)
	}
}
