package composer

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const (
	// MaxChars is the largest number of characters (runes) the buffer holds.
	MaxChars = 100_000
	// UndoDepth is the number of edit steps kept for undo and redo.
	UndoDepth = 200
	// KillRingSize is the number of kills kept for yank.
	KillRingSize = 30
)

// TruncationNotice is the text shown when an insert was cut at MaxChars.
const TruncationNotice = "Input limit of 100,000 characters reached; extra text was dropped."

type editKind int

const (
	kindNone editKind = iota
	kindTyping
	kindKillForward
	kindKillBackward
	kindOther
)

type snapshot struct {
	text   string
	cursor int
	anchor int
}

// Buffer is a multi-line, grapheme-aware editing buffer. The cursor and the
// selection anchor are grapheme indexes. It is not safe for concurrent use.
type Buffer struct {
	g      []string // one grapheme cluster per element
	runes  int      // total runes in g
	cursor int
	anchor int // -1 when there is no selection
	goal   int // desired column for vertical motion, -1 when unset

	undo, redo []snapshot
	last       editKind

	kills       []string
	truncated   bool
	killPending bool // the last edit was a kill, so the next kill appends
}

// NewBuffer returns an empty buffer.
func NewBuffer() *Buffer { return &Buffer{anchor: -1, goal: -1} }

func split(s string) []string {
	var out []string
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		out = append(out, gr.Str())
	}
	return out
}

func runeCount(gs []string) int {
	n := 0
	for _, s := range gs {
		n += utf8.RuneCountInString(s)
	}
	return n
}

// Text returns the buffer content.
func (b *Buffer) Text() string { return strings.Join(b.g, "") }

// Len returns the number of characters (runes) in the buffer.
func (b *Buffer) Len() int { return b.runes }

// GraphemeLen returns the number of grapheme clusters in the buffer.
func (b *Buffer) GraphemeLen() int { return len(b.g) }

// Cursor returns the cursor position as a grapheme index.
func (b *Buffer) Cursor() int { return b.cursor }

// Truncated reports whether an insert was cut at MaxChars since the last
// ClearTruncated call.
func (b *Buffer) Truncated() bool { return b.truncated }

// ClearTruncated resets the truncation flag.
func (b *Buffer) ClearTruncated() { b.truncated = false }

// Notice returns the truncation notice, or "" when nothing was truncated.
func (b *Buffer) Notice() string {
	if b.truncated {
		return TruncationNotice
	}
	return ""
}

// Position returns the cursor line and column (both zero-based, in graphemes).
func (b *Buffer) Position() (line, col int) {
	for i := 0; i < b.cursor; i++ {
		if b.g[i] == "\n" {
			line++
			col = 0
		} else {
			col++
		}
	}
	return
}

// SetText replaces the content without recording history, clears history and
// selection, and puts the cursor at the end. Text beyond MaxChars is dropped
// and flagged.
func (b *Buffer) SetText(s string) {
	s = normalize(s)
	gs, cut := fit(split(s), MaxChars)
	b.g, b.runes = gs, runeCount(gs)
	b.cursor, b.anchor, b.goal = len(gs), -1, -1
	b.undo, b.redo, b.last, b.killPending = nil, nil, kindNone, false
	if cut {
		b.truncated = true
	}
}

func normalize(s string) string {
	if strings.Contains(s, "\r") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return s
}

// fit keeps whole graphemes while the rune total stays within limit.
func fit(gs []string, limit int) ([]string, bool) {
	n := 0
	for i, s := range gs {
		n += utf8.RuneCountInString(s)
		if n > limit {
			return gs[:i], true
		}
	}
	return gs, false
}

// ---- history ----

func (b *Buffer) snap() snapshot {
	return snapshot{text: b.Text(), cursor: b.cursor, anchor: b.anchor}
}

func (b *Buffer) restore(s snapshot) {
	b.g = split(s.text)
	b.runes = runeCount(b.g)
	b.cursor, b.anchor, b.goal = s.cursor, s.anchor, -1
	if b.cursor > len(b.g) {
		b.cursor = len(b.g)
	}
	if b.anchor > len(b.g) {
		b.anchor = len(b.g)
	}
}

// record saves the pre-edit state unless the edit coalesces into the
// previous typing step.
func (b *Buffer) record(k editKind) {
	if k == kindTyping && b.last == kindTyping {
		b.redo = nil
		return
	}
	b.undo = append(b.undo, b.snap())
	if len(b.undo) > UndoDepth {
		b.undo = append([]snapshot(nil), b.undo[len(b.undo)-UndoDepth:]...)
	}
	b.redo = nil
	b.last = k
}

// Undo reverts the last edit step. It reports whether anything changed.
func (b *Buffer) Undo() bool {
	if len(b.undo) == 0 {
		return false
	}
	b.redo = append(b.redo, b.snap())
	if len(b.redo) > UndoDepth {
		b.redo = b.redo[1:]
	}
	s := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]
	b.restore(s)
	b.last, b.killPending = kindNone, false
	return true
}

// Redo reapplies the last undone step. It reports whether anything changed.
func (b *Buffer) Redo() bool {
	if len(b.redo) == 0 {
		return false
	}
	b.undo = append(b.undo, b.snap())
	if len(b.undo) > UndoDepth {
		b.undo = b.undo[1:]
	}
	s := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]
	b.restore(s)
	b.last, b.killPending = kindNone, false
	return true
}

// ---- selection ----

// HasSelection reports whether a non-empty selection exists.
func (b *Buffer) HasSelection() bool { return b.anchor >= 0 && b.anchor != b.cursor }

// Selection returns the selected grapheme range [start, end).
func (b *Buffer) Selection() (start, end int) {
	if !b.HasSelection() {
		return b.cursor, b.cursor
	}
	if b.anchor < b.cursor {
		return b.anchor, b.cursor
	}
	return b.cursor, b.anchor
}

// SelectedText returns the selected text.
func (b *Buffer) SelectedText() string {
	s, e := b.Selection()
	return strings.Join(b.g[s:e], "")
}

// SelectAll selects the whole buffer with the cursor at the end.
func (b *Buffer) SelectAll() {
	b.anchor, b.cursor, b.goal = 0, len(b.g), -1
	b.last, b.killPending = kindNone, false
}

// ClearSelection drops the selection.
func (b *Buffer) ClearSelection() { b.anchor = -1 }

// ---- motion ----

// move runs a motion to target; with extend it grows the selection.
func (b *Buffer) move(target int, extend, keepGoal bool) {
	if extend {
		if b.anchor < 0 {
			b.anchor = b.cursor
		}
	} else {
		b.anchor = -1
	}
	b.cursor = target
	if !keepGoal {
		b.goal = -1
	}
	b.last, b.killPending = kindNone, false
}

// Left moves one grapheme left. Without extend a selection collapses to its start.
func (b *Buffer) Left(extend bool) {
	if !extend && b.HasSelection() {
		s, _ := b.Selection()
		b.move(s, false, false)
		return
	}
	b.move(max(b.cursor-1, 0), extend, false)
}

// Right moves one grapheme right. Without extend a selection collapses to its end.
func (b *Buffer) Right(extend bool) {
	if !extend && b.HasSelection() {
		_, e := b.Selection()
		b.move(e, false, false)
		return
	}
	b.move(min(b.cursor+1, len(b.g)), extend, false)
}

func isWord(g string) bool {
	for _, r := range g {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return true
		}
	}
	return false
}

func (b *Buffer) wordLeftIdx(i int) int {
	for i > 0 && !isWord(b.g[i-1]) {
		i--
	}
	for i > 0 && isWord(b.g[i-1]) {
		i--
	}
	return i
}

func (b *Buffer) wordRightIdx(i int) int {
	for i < len(b.g) && !isWord(b.g[i]) {
		i++
	}
	for i < len(b.g) && isWord(b.g[i]) {
		i++
	}
	return i
}

// WordLeft moves to the start of the previous word.
func (b *Buffer) WordLeft(extend bool) { b.move(b.wordLeftIdx(b.cursor), extend, false) }

// WordRight moves to the end of the next word.
func (b *Buffer) WordRight(extend bool) { b.move(b.wordRightIdx(b.cursor), extend, false) }

func (b *Buffer) lineStartIdx(i int) int {
	for i > 0 && b.g[i-1] != "\n" {
		i--
	}
	return i
}

func (b *Buffer) lineEndIdx(i int) int {
	for i < len(b.g) && b.g[i] != "\n" {
		i++
	}
	return i
}

// LineStart moves to the start of the current line.
func (b *Buffer) LineStart(extend bool) { b.move(b.lineStartIdx(b.cursor), extend, false) }

// LineEnd moves to the end of the current line.
func (b *Buffer) LineEnd(extend bool) { b.move(b.lineEndIdx(b.cursor), extend, false) }

// BufferStart moves to the start of the buffer.
func (b *Buffer) BufferStart(extend bool) { b.move(0, extend, false) }

// BufferEnd moves to the end of the buffer.
func (b *Buffer) BufferEnd(extend bool) { b.move(len(b.g), extend, false) }

// Up moves to the previous line, keeping the column where possible. It
// reports false when the cursor is already on the first line.
func (b *Buffer) Up(extend bool) bool {
	ls := b.lineStartIdx(b.cursor)
	if ls == 0 {
		return false
	}
	if b.goal < 0 {
		b.goal = b.cursor - ls
	}
	prevStart := b.lineStartIdx(ls - 1)
	b.move(min(prevStart+b.goal, ls-1), extend, true)
	return true
}

// Down moves to the next line, keeping the column where possible. It
// reports false when the cursor is already on the last line.
func (b *Buffer) Down(extend bool) bool {
	le := b.lineEndIdx(b.cursor)
	if le >= len(b.g) {
		return false
	}
	if b.goal < 0 {
		b.goal = b.cursor - b.lineStartIdx(b.cursor)
	}
	next := le + 1
	b.move(min(next+b.goal, b.lineEndIdx(next)), extend, true)
	return true
}

// ---- editing ----

// replace swaps graphemes [s,e) for ins and puts the cursor after ins.
func (b *Buffer) replace(s, e int, ins []string) {
	out := make([]string, 0, len(b.g)-(e-s)+len(ins))
	out = append(out, b.g[:s]...)
	out = append(out, ins...)
	out = append(out, b.g[e:]...)
	b.g = out
	b.runes = runeCount(out)
	b.cursor = s + len(ins)
	b.anchor, b.goal = -1, -1
}

// insert inserts text at the cursor (replacing any selection), truncating at
// MaxChars. It reports whether the buffer changed.
func (b *Buffer) insert(text string, k editKind) bool {
	text = normalize(text)
	if text == "" {
		return false
	}
	s, e := b.Selection()
	room := MaxChars - (b.runes - runeCount(b.g[s:e]))
	ins, cut := fit(split(text), room)
	if cut {
		b.truncated = true
	}
	if len(ins) == 0 && s == e {
		return false
	}
	b.record(k)
	b.replace(s, e, ins)
	b.killPending = false
	return true
}

// Insert inserts typed or pasted text at the cursor, replacing a selection.
// Consecutive single-grapheme typing coalesces into one undo step. Text
// beyond MaxChars is dropped and Truncated reports true.
func (b *Buffer) Insert(text string) bool {
	k := kindOther
	if utf8.RuneCountInString(text) > 0 && len(split(text)) == 1 && text != "\n" && text != "\r" && text != "\r\n" && !b.HasSelection() {
		k = kindTyping
	}
	return b.insert(text, k)
}

// InsertNewline inserts a line break at the cursor.
func (b *Buffer) InsertNewline() bool { return b.insert("\n", kindOther) }

// DeleteBackward deletes the selection, or the grapheme before the cursor.
func (b *Buffer) DeleteBackward() bool {
	s, e := b.Selection()
	if s == e {
		if s == 0 {
			return false
		}
		s--
	}
	b.record(kindOther)
	b.replace(s, e, nil)
	b.killPending = false
	return true
}

// DeleteForward deletes the selection, or the grapheme after the cursor.
func (b *Buffer) DeleteForward() bool {
	s, e := b.Selection()
	if s == e {
		if e >= len(b.g) {
			return false
		}
		e++
	}
	b.record(kindOther)
	b.replace(s, e, nil)
	b.killPending = false
	return true
}

// ---- kill ring ----

func (b *Buffer) pushKill(text string, forward bool) {
	if text == "" {
		return
	}
	if b.killPending && len(b.kills) > 0 {
		last := len(b.kills) - 1
		if forward {
			b.kills[last] += text
		} else {
			b.kills[last] = text + b.kills[last]
		}
		return
	}
	b.kills = append(b.kills, text)
	if len(b.kills) > KillRingSize {
		b.kills = b.kills[1:]
	}
}

func (b *Buffer) kill(s, e int, forward bool) bool {
	if s >= e {
		return false
	}
	k := kindKillBackward
	if forward {
		k = kindKillForward
	}
	text := strings.Join(b.g[s:e], "")
	merge := b.killPending && b.last == k
	b.record(k)
	if !merge {
		b.killPending = false
	}
	b.pushKill(text, forward)
	b.replace(s, e, nil)
	b.killPending = true
	return true
}

// KillToLineEnd removes text from the cursor to the end of the line; at a
// line end it removes the line break. Consecutive kills extend one ring entry.
func (b *Buffer) KillToLineEnd() bool {
	le := b.lineEndIdx(b.cursor)
	if le == b.cursor && le < len(b.g) {
		le++
	}
	return b.kill(b.cursor, le, true)
}

// KillToLineStart removes text from the start of the line to the cursor.
func (b *Buffer) KillToLineStart() bool {
	return b.kill(b.lineStartIdx(b.cursor), b.cursor, false)
}

// KillWordBackward removes the word before the cursor.
func (b *Buffer) KillWordBackward() bool { return b.kill(b.wordLeftIdx(b.cursor), b.cursor, false) }

// KillWordForward removes the word after the cursor.
func (b *Buffer) KillWordForward() bool { return b.kill(b.cursor, b.wordRightIdx(b.cursor), true) }

// CutSelection moves the selection into the kill ring.
func (b *Buffer) CutSelection() bool {
	if !b.HasSelection() {
		return false
	}
	s, e := b.Selection()
	b.killPending = false
	b.last = kindNone
	return b.kill(s, e, true)
}

// Yank inserts the most recent kill at the cursor.
func (b *Buffer) Yank() bool {
	if len(b.kills) == 0 {
		return false
	}
	return b.insert(b.kills[len(b.kills)-1], kindOther)
}

// KillRing returns a copy of the kill ring, oldest first.
func (b *Buffer) KillRing() []string { return append([]string(nil), b.kills...) }

// DeleteLine removes the line of the cursor with one line break, and reports
// whether anything was removed.
func (b *Buffer) DeleteLine() bool {
	s, e := b.lineStartIdx(b.cursor), b.lineEndIdx(b.cursor)
	if e < len(b.g) {
		e++ // the break after the line
	} else if s > 0 {
		s-- // the last line takes the break before it
	}
	return b.kill(s, e, true)
}
