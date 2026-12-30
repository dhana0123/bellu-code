package statefiles

// Gap tests of task 23.35 for frecency.json (Requirement 22.73): the file on
// disk after a round trip, the cap of 1000 entries in the file, a corrupt file
// that falls back to an empty list with the notice of 15.9, and a data
// directory that cannot be written, which keeps the uses in memory.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestFrecencyFileRoundTripKeepsCountAndTime(t *testing.T) {
	dir := t.TempDir()
	notices := 0
	s := Open(dir, func(string) { notices++ })
	f := s.Frecency()
	f.Record("/p/a.go", 1000)
	f.Record("/p/b.go", 2000)
	f.Record("/p/a.go", 3000)

	raw, err := os.ReadFile(filepath.Join(dir, "tui", "frecency.json"))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []FrecencyEntry
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("frecency.json is not JSON: %v\n%s", err, raw)
	}
	want := []FrecencyEntry{{Path: "/p/a.go", Frequency: 2, LastOpen: 3000}, {Path: "/p/b.go", Frequency: 1, LastOpen: 2000}}
	if fmt.Sprint(onDisk) != fmt.Sprint(want) {
		t.Fatalf("file holds %v, want %v", onDisk, want)
	}
	// A second run reads the same entries and keeps counting from them.
	s2 := Open(dir, nil)
	if got := s2.Frecency().Entries(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("reloaded %v, want %v", got, want)
	}
	s2.Frecency().Record("/p/b.go", 4000)
	if e, _ := s2.Frecency().Get("/p/b.go"); e.Frequency != 2 || e.LastOpen != 4000 {
		t.Fatalf("b.go after the second run: %+v", e)
	}
	if notices != 0 {
		t.Fatalf("a healthy file showed %d notices", notices)
	}
}

func TestFrecencyFileKeepsTheNewestThousand(t *testing.T) {
	dir := t.TempDir()
	f := Open(dir, nil).Frecency()
	for i := 0; i < MaxFrecencyEntries+25; i++ {
		f.Record(fmt.Sprintf("/p/%04d.go", i), int64(1000+i))
	}
	var onDisk []FrecencyEntry
	raw, err := os.ReadFile(filepath.Join(dir, "tui", "frecency.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if len(onDisk) != MaxFrecencyEntries {
		t.Fatalf("file holds %d entries, want %d", len(onDisk), MaxFrecencyEntries)
	}
	if onDisk[0].Path != fmt.Sprintf("/p/%04d.go", MaxFrecencyEntries+24) {
		t.Fatalf("newest entry is %s", onDisk[0].Path)
	}
	for _, e := range onDisk {
		if e.Path == "/p/0000.go" || e.Path == "/p/0024.go" {
			t.Fatalf("an old entry survived: %s", e.Path)
		}
	}
}

func TestFrecencyCorruptFileFallsBackToMemoryWithTheNotice(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tui"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tui", "frecency.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	s := Open(dir, func(m string) { got = append(got, m) })
	f := s.Frecency()
	if n := len(f.Entries()); n != 0 {
		t.Fatalf("a corrupt file gave %d entries", n)
	}
	if len(got) != 1 || got[0] != UnavailableNotice {
		t.Fatalf("notices %q, want the unavailable notice once", got)
	}
	// Recording still works, and the next load of the new file is valid.
	f.Record("/p/a.go", 5)
	if e, ok := f.Get("/p/a.go"); !ok || e.Frequency != 1 {
		t.Fatalf("entry after the fallback: %+v %v", e, ok)
	}
	var back []FrecencyEntry
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &back); err != nil || len(back) != 1 {
		t.Fatalf("the file was not rewritten: %q %v", raw, err)
	}
	if len(got) != 1 {
		t.Fatalf("the notice repeated: %q", got)
	}
}

func TestFrecencyUnwritableDirectoryKeepsTheUsesInMemory(t *testing.T) {
	dir := t.TempDir()
	// The data directory is a file, so tui/ can be neither created nor read.
	blocker := filepath.Join(dir, "data")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	s := Open(blocker, func(m string) { got = append(got, m) })
	f := s.Frecency()
	f.Record("/p/a.go", 10)
	f.Record("/p/a.go", 20)
	if e, ok := f.Get("/p/a.go"); !ok || e.Frequency != 2 || e.LastOpen != 20 {
		t.Fatalf("uses lost without a writable directory: %+v %v", e, ok)
	}
	if len(got) != 1 || got[0] != UnavailableNotice {
		t.Fatalf("notices %q, want the unavailable notice once", got)
	}
}
