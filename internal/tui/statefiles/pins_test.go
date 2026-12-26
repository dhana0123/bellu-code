package statefiles

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPinsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := OpenPins(dir, func(string) { t.Error("unexpected notice") })
	for _, id := range []string{"b", "a", "c"} {
		if !p.Toggle(id) {
			t.Fatalf("pin %s", id)
		}
	}
	if p.Toggle("a") {
		t.Fatal("second toggle must unpin")
	}
	want := []string{"b", "c"}
	if got := p.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("list %v, want %v", got, want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tui", "pins.json"))
	if err != nil || string(raw) != `["b","c"]` {
		t.Fatalf("file %q %v", raw, err)
	}
	q := OpenPins(dir, nil)
	if got := q.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reload %v, want %v", got, want)
	}
	if !q.Has("b") || q.Has("a") {
		t.Fatal("Has")
	}
}

func TestPinsPruneDropsMissingSessions(t *testing.T) {
	dir := t.TempDir()
	p := OpenPins(dir, nil)
	p.Toggle("a")
	p.Toggle("b")
	p.Toggle("c")
	if !p.Prune(func(id string) bool { return id != "b" }) {
		t.Fatal("prune reported no change")
	}
	if p.Prune(func(string) bool { return true }) {
		t.Fatal("second prune changed something")
	}
	if got := OpenPins(dir, nil).List(); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("saved %v", got)
	}
}

func TestPinsBadFileStartsEmptyWithOneNotice(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tui"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tui", "pins.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := 0
	p := OpenPins(dir, func(string) { n++ })
	if len(p.List()) != 0 || n != 1 {
		t.Fatalf("list %v notices %d", p.List(), n)
	}
	p.fallback()
	if n != 1 {
		t.Fatal("notice repeated")
	}
}

func TestStorePinsShareDirectory(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	s.Pins().Toggle("x")
	if s.Pins() != s.Pins() {
		t.Fatal("Pins must return one value")
	}
	if got := OpenPins(dir, nil).List(); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("got %v", got)
	}
	m := NewMemory().Pins()
	m.Toggle("y")
	if !m.Has("y") {
		t.Fatal("memory pins")
	}
}
