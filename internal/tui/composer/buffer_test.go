package composer

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func typeString(b *Buffer, s string) {
	for _, r := range s {
		b.Insert(string(r))
	}
}

func TestInsertAndNewline(t *testing.T) {
	b := NewBuffer()
	typeString(b, "ab")
	b.InsertNewline()
	typeString(b, "cd")
	if got := b.Text(); got != "ab\ncd" {
		t.Fatalf("text = %q", got)
	}
	if l, c := b.Position(); l != 1 || c != 2 {
		t.Fatalf("position = %d,%d", l, c)
	}
	b.Insert("x\r\ny")
	if got := b.Text(); got != "ab\ncdx\ny" {
		t.Fatalf("CRLF not normalized: %q", got)
	}
}

func TestGraphemeMotionAndDelete(t *testing.T) {
	b := NewBuffer()
	b.SetText("a👨‍👩‍👧e\u0301b") // family emoji, e + combining acute
	if b.GraphemeLen() != 4 {
		t.Fatalf("graphemes = %d", b.GraphemeLen())
	}
	b.Left(false)
	b.Left(false)
	b.DeleteBackward() // removes the family emoji as one unit
	if got := b.Text(); got != "ae\u0301b" {
		t.Fatalf("text = %q", got)
	}
	b.DeleteForward() // removes e + combining mark together
	if got := b.Text(); got != "ab" {
		t.Fatalf("text = %q", got)
	}
}

func TestWordLineBufferMotion(t *testing.T) {
	b := NewBuffer()
	b.SetText("foo bar\nbaz qux")
	b.BufferStart(false)
	b.WordRight(false)
	if b.Cursor() != 3 {
		t.Fatalf("WordRight cursor = %d", b.Cursor())
	}
	b.WordRight(false)
	b.WordLeft(false)
	if b.Cursor() != 4 {
		t.Fatalf("WordLeft cursor = %d", b.Cursor())
	}
	b.LineEnd(false)
	if b.Cursor() != 7 {
		t.Fatalf("LineEnd cursor = %d", b.Cursor())
	}
	b.Down(false)
	b.LineStart(false)
	if b.Cursor() != 8 {
		t.Fatalf("LineStart cursor = %d", b.Cursor())
	}
	b.BufferEnd(false)
	if b.Cursor() != b.GraphemeLen() {
		t.Fatal("BufferEnd")
	}
	if b.Down(false) {
		t.Fatal("Down on last line must report false")
	}
	b.BufferStart(false)
	if b.Up(false) {
		t.Fatal("Up on first line must report false")
	}
}

func TestVerticalMotionKeepsColumn(t *testing.T) {
	b := NewBuffer()
	b.SetText("abcdef\nab\nabcdef")
	b.BufferStart(false)
	for i := 0; i < 5; i++ {
		b.Right(false)
	}
	b.Down(false) // short line clamps to column 2
	if l, c := b.Position(); l != 1 || c != 2 {
		t.Fatalf("pos = %d,%d", l, c)
	}
	b.Down(false) // goal column 5 restored
	if l, c := b.Position(); l != 2 || c != 5 {
		t.Fatalf("pos = %d,%d", l, c)
	}
}

func TestSelection(t *testing.T) {
	b := NewBuffer()
	b.SetText("hello world")
	b.BufferStart(false)
	b.WordRight(true)
	if got := b.SelectedText(); got != "hello" {
		t.Fatalf("selected %q", got)
	}
	b.Insert("bye")
	if got := b.Text(); got != "bye world" {
		t.Fatalf("text = %q", got)
	}
	b.SelectAll()
	if b.SelectedText() != "bye world" {
		t.Fatal("SelectAll")
	}
	b.Left(false)
	if b.HasSelection() || b.Cursor() != 0 {
		t.Fatal("Left should collapse selection to start")
	}
}

func TestUndoRedoCoalescing(t *testing.T) {
	b := NewBuffer()
	typeString(b, "hello")
	b.InsertNewline()
	typeString(b, "yo")
	b.Undo()
	if got := b.Text(); got != "hello\n" {
		t.Fatalf("after undo 1: %q", got)
	}
	b.Undo()
	if got := b.Text(); got != "hello" {
		t.Fatalf("after undo 2: %q", got)
	}
	b.Undo()
	if got := b.Text(); got != "" {
		t.Fatalf("after undo 3: %q", got)
	}
	if b.Undo() {
		t.Fatal("Undo with empty history must report false")
	}
	b.Redo()
	b.Redo()
	b.Redo()
	if got := b.Text(); got != "hello\nyo" {
		t.Fatalf("after redo: %q", got)
	}
	b.Left(false)
	typeString(b, "!")
	b.Undo()
	if got := b.Text(); got != "hello\nyo" {
		t.Fatalf("motion must break coalescing: %q", got)
	}
}

func TestUndoRingBounded(t *testing.T) {
	b := NewBuffer()
	for i := 0; i < UndoDepth+50; i++ {
		b.InsertNewline()
	}
	n := 0
	for b.Undo() {
		n++
	}
	if n != UndoDepth {
		t.Fatalf("undo steps = %d, want %d", n, UndoDepth)
	}
	if strings.Count(b.Text(), "\n") != 50 {
		t.Fatalf("remaining newlines = %d", strings.Count(b.Text(), "\n"))
	}
}

func TestKillAndYank(t *testing.T) {
	b := NewBuffer()
	b.SetText("one two three")
	b.BufferStart(false)
	b.KillWordForward()
	b.KillWordForward() // appends to the same ring entry
	if got := b.KillRing(); len(got) != 1 || got[0] != "one two" {
		t.Fatalf("ring = %q", got)
	}
	if b.Text() != " three" {
		t.Fatalf("text = %q", b.Text())
	}
	b.BufferEnd(false)
	b.Yank()
	if b.Text() != " threeone two" {
		t.Fatalf("text = %q", b.Text())
	}
	b.SetText("ab\ncd")
	b.BufferStart(false)
	b.KillToLineEnd()
	b.KillToLineEnd() // removes the line break
	if b.Text() != "cd" {
		t.Fatalf("text = %q", b.Text())
	}
	b.Undo()
	b.Undo()
	if b.Text() != "ab\ncd" {
		t.Fatalf("undo kill: %q", b.Text())
	}
}

func TestLimitTruncates(t *testing.T) {
	b := NewBuffer()
	b.Insert(strings.Repeat("a", MaxChars-2))
	if b.Truncated() {
		t.Fatal("unexpected truncation")
	}
	b.Insert("bcdef")
	if b.Len() != MaxChars || !b.Truncated() || b.Notice() == "" {
		t.Fatalf("len=%d truncated=%v", b.Len(), b.Truncated())
	}
	if !strings.HasSuffix(b.Text(), "bc") {
		t.Fatal("expected leading part of the insert to be kept")
	}
	if b.Insert("z") {
		t.Fatal("insert at the limit must be a no-op")
	}
	b.ClearTruncated()
	if b.Truncated() {
		t.Fatal("flag not cleared")
	}
}

// Feature: bellu-code-tui, Property 15 (buffer part): edits are reversible and bounded
// **Validates: Requirements 5.1**
func TestPropertyEditsReversibleAndBounded(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		b := NewBuffer()
		pieces := rapid.SliceOfN(rapid.SampledFrom([]string{"a", "b", " ", "é", "👍", "x y", "\n"}), 1, 40).Draw(t, "pieces")
		var states []string
		for _, p := range pieces {
			before := b.Text()
			if rapid.Bool().Draw(t, "newline") {
				b.InsertNewline()
			} else {
				b.Insert(p)
			}
			if b.Text() != before {
				// Break coalescing so every insert is its own step.
				b.Left(false)
				b.Right(false)
				states = append(states, before)
			}
			if b.Len() > MaxChars {
				t.Fatal("over limit")
			}
		}
		for i := len(states) - 1; i >= 0; i-- {
			if !b.Undo() || b.Text() != states[i] {
				t.Fatalf("undo step %d: got %q want %q", i, b.Text(), states[i])
			}
		}
	})
}
