package composer

import (
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var edPieces = []string{"a", "b", " ", "é", "👍", "x y", "foo_bar", "\n", "line one\nline two", "e\u0301"}

func edMotion(t *rapid.T, b *Buffer) {
	n := rapid.IntRange(0, 3).Draw(t, "motions")
	for i := 0; i < n; i++ {
		ext := rapid.Bool().Draw(t, "extend")
		switch rapid.IntRange(0, 11).Draw(t, "motion") {
		case 0:
			b.Left(ext)
		case 1:
			b.Right(ext)
		case 2:
			b.WordLeft(ext)
		case 3:
			b.WordRight(ext)
		case 4:
			b.LineStart(ext)
		case 5:
			b.LineEnd(ext)
		case 6:
			b.BufferStart(ext)
		case 7:
			b.BufferEnd(ext)
		case 8:
			b.Up(ext)
		case 9:
			b.Down(ext)
		case 10:
			b.SelectAll()
		case 11:
			b.ClearSelection()
		}
	}
}

// edEdit applies one random edit (including EditOps and Undo/Redo) and
// returns whether it was an undo or redo.
func edEdit(t *rapid.T, b *Buffer, before *snapshot) (isUndo, isRedo bool) {
	switch rapid.IntRange(0, 15).Draw(t, "edit") {
	case 0, 1, 2:
		b.Insert(rapid.SampledFrom(edPieces).Draw(t, "piece"))
	case 3:
		b.InsertNewline()
	case 4:
		b.DeleteBackward()
	case 5:
		b.DeleteForward()
	case 6:
		b.KillToLineEnd()
	case 7:
		b.KillToLineStart()
	case 8:
		b.KillWordBackward()
	case 9:
		b.KillWordForward()
	case 10:
		b.CutSelection()
	case 11:
		b.Yank()
	case 12:
		// selection replace
		b.Left(true)
		b.WordLeft(true)
		if before != nil {
			*before = b.snap() // the selection motion is not an edit
		}
		b.Insert(rapid.SampledFrom(edPieces).Draw(t, "repl"))
	case 13:
		op := rapid.SampledFrom([]EditOp{OpDeleteWordForward, OpKillToLineStart}).Draw(t, "editop")
		op.Apply(b)
	case 14:
		OpUndo.Apply(b)
		return true, false
	case 15:
		OpRedo.Apply(b)
		return false, true
	}
	return false, false
}

// Feature: bellu-code-tui, Property 15: Composer edits are reversible and bounded
// **Validates: Requirements 5.1**
func TestPropEditSequencesReversible(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		b := NewBuffer()
		b.SetText(rapid.SampledFrom([]string{"", "seed", "two\nlines", "héllo 👍"}).Draw(t, "seed"))
		initial := b.snap()

		var states, future []snapshot // states: pre-edit snapshots, future: redo targets
		steps := rapid.IntRange(1, 60).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			edMotion(t, b)
			before := b.snap()
			undoLen := len(b.undo)
			isUndo, isRedo := edEdit(t, b, &before)
			switch {
			case isUndo:
				if len(states) > 0 {
					top := states[len(states)-1]
					if b.snap() != top {
						t.Fatalf("undo restored %+v, want %+v", b.snap(), top)
					}
					states = states[:len(states)-1]
					future = append(future, before)
				}
			case isRedo:
				if len(future) > 0 {
					top := future[len(future)-1]
					if b.snap() != top {
						t.Fatalf("redo restored %+v, want %+v", b.snap(), top)
					}
					future = future[:len(future)-1]
					states = append(states, before)
				}
			case len(b.undo) > undoLen:
				states = append(states, before)
				future = nil
			}
			if b.Len() > MaxChars || b.Len() != utf8.RuneCountInString(b.Text()) {
				t.Fatalf("bad length %d", b.Len())
			}
			if len(b.undo) != len(states) {
				t.Fatalf("undo depth %d, model %d", len(b.undo), len(states))
			}
		}

		// Replay any pending redo so the final state is the fully redone one.
		for len(future) > 0 {
			prev := b.snap()
			if !b.Redo() || b.snap() != future[len(future)-1] {
				t.Fatalf("pending redo did not replay")
			}
			future = future[:len(future)-1]
			states = append(states, prev)
		}
		final := b.snap()
		depth := len(states)
		n := 0
		for b.Undo() {
			n++
			want := states[depth-n]
			if b.snap() != want {
				t.Fatalf("undo step %d: got %+v want %+v", n, b.snap(), want)
			}
		}
		if n != depth {
			t.Fatalf("undid %d steps, want %d", n, depth)
		}
		if b.Text() != initial.text {
			t.Fatalf("after full undo %q, want %q", b.Text(), initial.text)
		}
		m := 0
		for b.Redo() {
			m++
		}
		if m != n {
			t.Fatalf("redid %d steps, want %d", m, n)
		}
		if b.snap() != final {
			t.Fatalf("after full redo %+v, want %+v", b.snap(), final)
		}
	})
}

// Feature: bellu-code-tui, Property 15: Composer edits are reversible and bounded
// **Validates: Requirements 5.1**
func TestPropEditLengthNeverExceedsMax(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		b := NewBuffer()
		steps := rapid.IntRange(1, 10).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			edMotion(t, b)
			if rapid.IntRange(0, 2).Draw(t, "big") == 0 {
				piece := rapid.SampledFrom([]string{"a", "é", "👍", "ab\n"}).Draw(t, "unit")
				reps := rapid.IntRange(1, 60_000).Draw(t, "reps")
				b.Insert(strings.Repeat(piece, reps))
			} else {
				edEdit(t, b, nil)
			}
			if b.Len() > MaxChars {
				t.Fatalf("len %d exceeds %d", b.Len(), MaxChars)
			}
		}
		for b.Undo() {
			if b.Len() > MaxChars {
				t.Fatalf("len %d after undo exceeds max", b.Len())
			}
		}
		for b.Redo() {
			if b.Len() > MaxChars {
				t.Fatalf("len %d after redo exceeds max", b.Len())
			}
		}
	})
}

// Feature: bellu-code-tui, Property 15: Composer edits are reversible and bounded
// **Validates: Requirements 5.1**
func TestPropEditUndoDepthBounded(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		b := NewBuffer()
		n := rapid.IntRange(1, 2*UndoDepth+50).Draw(t, "n")
		for i := 0; i < n; i++ {
			b.BufferEnd(false) // a motion ends typing coalescing
			b.Insert(rapid.SampledFrom([]string{"a", "b", "é"}).Draw(t, "ch"))
			if len(b.undo) > UndoDepth || len(b.redo) > UndoDepth {
				t.Fatalf("history exceeds depth: undo=%d redo=%d", len(b.undo), len(b.redo))
			}
		}
		want := min(n, UndoDepth)
		u := 0
		for b.Undo() {
			u++
			if len(b.redo) > UndoDepth {
				t.Fatalf("redo depth %d exceeds %d", len(b.redo), UndoDepth)
			}
		}
		if u != want {
			t.Fatalf("undid %d steps, want %d", u, want)
		}
		r := 0
		for b.Redo() {
			r++
		}
		if r != u {
			t.Fatalf("redid %d steps, want %d", r, u)
		}
	})
}
