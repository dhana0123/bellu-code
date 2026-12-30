package composer

import "testing"

func TestEditOps(t *testing.T) {
	b := NewBuffer()
	b.Insert("hello world")
	OpBufferStart.Apply(b)
	if b.Cursor() != 0 {
		t.Fatal("buffer start")
	}
	OpBufferEnd.Apply(b)
	if b.Cursor() != 11 {
		t.Fatal("buffer end")
	}
	OpBufferStart.Apply(b)
	OpDeleteWordForward.Apply(b)
	if b.Text() != " world" || b.KillRing()[0] != "hello" {
		t.Fatalf("delete word forward: %q %v", b.Text(), b.KillRing())
	}
	OpBufferEnd.Apply(b)
	b.Left(false)
	b.Left(false)
	OpKillToLineStart.Apply(b)
	if b.Text() != "ld" || b.KillRing()[len(b.KillRing())-1] != " wor" {
		t.Fatalf("kill line start: %q %v", b.Text(), b.KillRing())
	}
	OpUndo.Apply(b)
	if b.Text() != " world" {
		t.Fatalf("undo: %q", b.Text())
	}
	if !OpRedo.Apply(b) || b.Text() != "ld" {
		t.Fatalf("redo: %q", b.Text())
	}
}

func TestEditOpSelection(t *testing.T) {
	b := NewBuffer()
	b.Insert("ab cd")
	OpSelectLeft.Apply(b)
	OpSelectWordLeft.Apply(b)
	if b.SelectedText() != "cd" {
		t.Fatalf("selected %q", b.SelectedText())
	}
	b.Insert("X")
	if b.Text() != "ab X" {
		t.Fatalf("replace: %q", b.Text())
	}
	if !ApplyKey(b, "ctrl+a") || b.SelectedText() != "ab X" {
		t.Fatal("select all")
	}
	b.DeleteBackward()
	if b.Text() != "" {
		t.Fatal("delete selection")
	}
	if ApplyKey(b, "q") {
		t.Fatal("plain key is not an edit key")
	}
}

func TestEditKeysAllMapToNamedOps(t *testing.T) {
	for k, op := range DefaultEditKeys {
		if op.String() == "" {
			t.Fatalf("key %q has unnamed op", k)
		}
	}
}

func TestKillToLineStartIsAltU(t *testing.T) {
	if DefaultEditKeys["alt+u"] != OpKillToLineStart {
		t.Fatal("alt+u must kill to line start")
	}
	if _, ok := DefaultEditKeys["ctrl+u"]; ok {
		t.Fatal("ctrl+u is half-page-up in the Session_View, not an edit key")
	}
}

func TestOpForAction(t *testing.T) {
	cases := map[string]EditOp{
		"composer.redo": OpRedo, "composer.select_all": OpSelectAll, "composer.buffer_end": OpBufferEnd,
		"composer.delete_word_forward": OpDeleteWordForward, "composer.kill_to_line_start": OpKillToLineStart,
		"composer.submit": OpNone, "app.copy": OpNone,
	}
	for a, want := range cases {
		if got := OpForAction(a); got != want {
			t.Fatalf("%s: %v want %v", a, got, want)
		}
	}
}
