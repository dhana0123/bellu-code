package statefiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutRoundTripsThroughLayoutJSON(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	if got := s.LoadLayout(); got != (Layout{}) {
		t.Fatalf("no file: %+v", got)
	}
	s.SaveLayout(Layout{SidebarWidth: 44})
	b, err := os.ReadFile(filepath.Join(dir, "tui", "layout.json"))
	if err != nil {
		t.Fatalf("layout.json was not written: %v", err)
	}
	if string(b) != `{"sidebar_width":44}` {
		t.Fatalf("file = %s", b)
	}
	if got := Open(dir, nil).LoadLayout(); got.SidebarWidth != 44 {
		t.Fatalf("next start reads %+v, want 44", got)
	}
}

func TestLayoutIgnoresNegativeWidthAndWorksInMemory(t *testing.T) {
	s := NewMemory()
	s.SaveLayout(Layout{SidebarWidth: -5})
	if got := s.LoadLayout(); got.SidebarWidth != 0 {
		t.Fatalf("negative width kept: %+v", got)
	}
	s.SaveLayout(Layout{SidebarWidth: 30})
	if got := s.LoadLayout(); got.SidebarWidth != 30 {
		t.Fatalf("memory store lost the value: %+v", got)
	}
}

func TestLayoutBrokenFileFallsBackToDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tui", "layout.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := 0
	s := Open(dir, func(string) { notes++ })
	if got := s.LoadLayout(); got != (Layout{}) {
		t.Fatalf("got %+v", got)
	}
	if notes == 0 {
		t.Fatal("an unreadable file must show the store notice")
	}
}
