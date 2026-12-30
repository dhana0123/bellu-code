package dialogs

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

func k(chord string) Key {
	c, err := keys.ParseChord(chord)
	if err != nil {
		panic(err)
	}
	return Key{Chord: c}
}

func typed(s string) Key { return Key{Chord: keys.Chord{Key: s}, Text: s} }

func items() []Item {
	return []Item{{ID: "m1", Title: "Claude Sonnet"}, {ID: "m2", Title: "GPT Five", Hint: "ctrl+g"}, {ID: "m3", Title: "Gemini Pro"}, {ID: "off", Title: "Offline", Disabled: true}}
}

func TestFuzzy(t *testing.T) {
	if _, ok := Fuzzy("gp", "GPT Five"); !ok {
		t.Fatal("subsequence should match")
	}
	if _, ok := Fuzzy("xz", "GPT Five"); ok {
		t.Fatal("non-subsequence matched")
	}
	a, _ := Fuzzy("gem", "Gemini")
	b, _ := Fuzzy("gem", "Gold and emerald mix")
	if a <= b {
		t.Fatalf("tight match should rank higher: %d %d", a, b)
	}
}

func TestSelectFilterCursorChoose(t *testing.T) {
	s := NewSelect("Models", items())
	if len(s.Visible()) != 4 {
		t.Fatal("all items visible with empty filter")
	}
	s.Key(k("down"))
	if r := s.Key(k("enter")); !r.Done || !r.Accepted || r.Value != "m2" {
		t.Fatalf("choose: %+v", r)
	}
	s = NewSelect("Models", items())
	for _, c := range "gem" {
		s.Key(typed(string(c)))
	}
	if v := s.Visible(); len(v) != 1 || v[0].ID != "m3" {
		t.Fatalf("filter: %+v", v)
	}
	s.Key(k("backspace"))
	if s.Filter() != "ge" {
		t.Fatalf("filter %q", s.Filter())
	}
	if r := s.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("cancel: %+v", r)
	}
}

func TestSelectEmptyAndDisabled(t *testing.T) {
	s := NewSelect("Models", items())
	s.SetFilter("zzz")
	if r := s.Key(k("enter")); r.Done {
		t.Fatal("enter on empty list must not close")
	}
	if out := strings.Join(s.Render(40, 8), "\n"); !strings.Contains(out, "No results") {
		t.Fatalf("empty indication missing:\n%s", out)
	}
	s.SetFilter("offline")
	if r := s.Key(k("enter")); r.Done {
		t.Fatal("disabled item chosen")
	}
}

func TestSelectCursorWrapsAndScrolls(t *testing.T) {
	s := NewSelect("Models", items())
	s.Key(k("up"))
	if s.Cursor() != 3 {
		t.Fatalf("wrap: %d", s.Cursor())
	}
	out := s.Render(30, 5) // 2 list rows
	if len(out) != 5 {
		t.Fatalf("rows: %d", len(out))
	}
	for _, l := range out {
		if render.Width(l) > 30 {
			t.Fatalf("line too wide: %q", l)
		}
	}
	if !strings.Contains(strings.Join(out, "\n"), "Offline") {
		t.Fatal("cursor row not scrolled into view")
	}
}

func TestSelectMouse(t *testing.T) {
	s := NewSelect("Models", items())
	s.Render(30, 10)
	if r := s.Mouse(Mouse{Y: 4}); !r.Done || r.Value != "m3" {
		t.Fatalf("click row 2: %+v", r)
	}
	s = NewSelect("Models", items())
	s.Render(30, 10)
	s.Mouse(Mouse{Wheel: 1})
	if s.Cursor() != 1 {
		t.Fatalf("wheel: %d", s.Cursor())
	}
	if r := s.Mouse(Mouse{Y: 0}); r.Done {
		t.Fatal("title click chose an item")
	}
}

func TestPromptValidateAndEdit(t *testing.T) {
	p := NewPrompt("Rename", "ab")
	p.Validate = func(v string) error {
		if len(v) < 3 {
			return errShort
		}
		return nil
	}
	if r := p.Key(k("enter")); r.Done {
		t.Fatal("invalid value accepted")
	}
	if p.Error() == "" || !strings.Contains(strings.Join(p.Render(30, 6), "\n"), "too short") {
		t.Fatal("error not shown")
	}
	p.Key(typed("c"))
	if p.Error() != "" {
		t.Fatal("error not cleared on edit")
	}
	if r := p.Key(k("enter")); !r.Done || !r.Accepted || r.Value != "abc" {
		t.Fatalf("%+v", r)
	}
	p.Key(k("backspace"))
	p.Key(k("ctrl+u"))
	if p.Value() != "" {
		t.Fatalf("value %q", p.Value())
	}
	if r := p.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatal("esc must cancel")
	}
}

type strErr string

func (e strErr) Error() string { return string(e) }

const errShort = strErr("too short")

func TestConfirmDefaultsToNo(t *testing.T) {
	c := NewConfirm("Delete", "Delete this session?")
	if r := c.Key(k("enter")); !r.Done || r.Accepted || r.Value != false {
		t.Fatalf("enter must default to No: %+v", r)
	}
	c = NewConfirm("Delete", "Delete this session?")
	c.Key(k("tab"))
	if r := c.Key(k("enter")); !r.Accepted {
		t.Fatal("tab then enter should confirm")
	}
	c = NewConfirm("Delete", "x")
	if r := c.Key(typed("y")); !r.Accepted || r.Value != true {
		t.Fatal("y confirms")
	}
	if r := NewConfirm("a", "b").Key(k("esc")); !r.Done || r.Accepted {
		t.Fatal("esc cancels")
	}
}

func TestAlertDismiss(t *testing.T) {
	a := NewAlert("Error", "line1\nline2")
	if r := a.Key(typed("x")); r.Done {
		t.Fatal("random key dismissed alert")
	}
	if r := a.Key(k("enter")); !r.Done {
		t.Fatal("enter dismisses")
	}
	if out := a.Render(20, 6); len(out) < 3 {
		t.Fatalf("render: %v", out)
	}
}
