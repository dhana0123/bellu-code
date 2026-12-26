package composer

import "testing"

func TestUnitParseSlashEdgeCases(t *testing.T) {
	cases := []struct {
		in, name, args string
		ok             bool
	}{
		{"/", "", "", false},
		{"/help", "help", "", true},
		{"/help   ", "help", "", true},
		{"/model  gpt 5 ", "model", "gpt 5", true},
		{"/ name", "", "", false},
		{" /help", "", "", false},
		{"help", "", "", false},
		{"/café ünï", "café", "ünï", true},
		{"/日本語\nx", "日本語", "x", true},
		{"/a\tb", "a", "b", true},
	}
	for _, c := range cases {
		n, a, ok := ParseSlash(c.in)
		if n != c.name || a != c.args || ok != c.ok {
			t.Errorf("ParseSlash(%q) = %q,%q,%v", c.in, n, a, ok)
		}
	}
}

func TestUnitMentionTrigger(t *testing.T) {
	cases := []struct {
		text  string
		query string
		open  bool
	}{
		{"@ma", "ma", true},
		{"see @ma", "ma", true},
		{"see\n@ma", "ma", true},
		{"(@ma", "", false},
		{"a.@ma", "", false},
		{"mail@x", "", false},
		{"@ma b", "", false},
		{"@", "", true},
	}
	for _, c := range cases {
		p := NewPopup(MentionPopup)
		got := p.Update(c.text, len([]rune(c.text)))
		if got != c.open || (c.open && p.Query() != c.query) {
			t.Errorf("%q: open=%v query=%q", c.text, got, p.Query())
		}
	}
}

func TestUnitSlashTriggerOnlyAtStart(t *testing.T) {
	p := NewPopup(SlashPopup)
	for _, s := range []string{" /he", "a /he", "/he llo"} {
		if p.Update(s, len([]rune(s))) {
			t.Errorf("%q should not open", s)
		}
	}
	if !p.Update("/", 1) || p.Query() != "" {
		t.Error("lone slash opens with empty query")
	}
	if p.Update("/日本 x", 3) != true || p.Query() != "日本" {
		t.Errorf("unicode query %q", p.Query())
	}
}

func TestUnitRedoClearedByNewEdit(t *testing.T) {
	b := NewBuffer()
	b.Insert("a")
	b.InsertNewline()
	b.Insert("b")
	if !b.Undo() {
		t.Fatal("undo")
	}
	b.Insert("z")
	if b.Redo() {
		t.Fatal("redo must be empty after a new edit")
	}
	if b.Text() == "" {
		t.Fatal("text lost")
	}
}

func TestUnitUndoRedoRoundTripAndEmpty(t *testing.T) {
	b := NewBuffer()
	if b.Undo() || b.Redo() {
		t.Fatal("empty history")
	}
	b.Insert("x")
	b.InsertNewline()
	b.Insert("y")
	before := b.Text()
	for b.Undo() {
	}
	if b.Text() != "" {
		t.Fatalf("fully undone: %q", b.Text())
	}
	for b.Redo() {
	}
	if b.Text() != before {
		t.Fatalf("redo %q want %q", b.Text(), before)
	}
}

func TestUnitDeleteAtBoundariesAndUnicode(t *testing.T) {
	b := NewBuffer()
	if b.DeleteBackward() || b.DeleteForward() {
		t.Fatal("nothing to delete")
	}
	b.SetText("a日👍🏽")
	b.BufferEnd(false)
	if !b.DeleteBackward() || b.Text() != "a日" {
		t.Fatalf("emoji cluster deleted whole: %q", b.Text())
	}
	b.BufferStart(false)
	if b.DeleteBackward() {
		t.Fatal("backward at start")
	}
	if !b.DeleteForward() || b.Text() != "日" {
		t.Fatalf("%q", b.Text())
	}
}

func TestUnitKillThenYankAfterMove(t *testing.T) {
	b := NewBuffer()
	b.SetText("hello world")
	b.BufferEnd(false)
	if !b.KillWordBackward() || b.Text() != "hello " {
		t.Fatalf("%q", b.Text())
	}
	b.BufferStart(false)
	if !b.Yank() || b.Text() != "worldhello " {
		t.Fatalf("%q", b.Text())
	}
	if !b.Undo() || b.Text() != "hello " {
		t.Fatalf("undo yank %q", b.Text())
	}
}

func TestUnitCursorClampsAtEdges(t *testing.T) {
	b := NewBuffer()
	b.SetText("ab")
	b.BufferStart(false)
	b.Left(false)
	if b.Cursor() != 0 {
		t.Fatal(b.Cursor())
	}
	b.BufferEnd(false)
	b.Right(false)
	if b.Cursor() != 2 {
		t.Fatal(b.Cursor())
	}
}
