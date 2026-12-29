// Package dialogs holds the reusable dialog primitives of the Bellu terminal UI:
// a filterable list select, a text prompt, a confirm and an alert. Every
// concrete dialog (model list, session list, rename, ...) is built from them.
//
// A Dialog is a small state machine. The app root gives it every key while it
// is on top of the dialog stack (Requirement 12.7) and closes it when a key
// result reports Done.
package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Key is one key press as a dialog sees it.
type Key struct {
	Chord  keys.Chord
	Text   string      // printable text of the press, "" for special keys
	Action keys.Action // dialog-context binding of the key, "" when none
}

// Is reports whether the key is the named chord without modifiers other than those in the name.
func (k Key) Is(chord string) bool {
	c, err := keys.ParseChord(chord)
	return err == nil && c == k.Chord
}

// Cancel reports whether the key asks to close the dialog.
func (k Key) Cancel() bool { return k.Action == keys.ActDialogCancel || k.Is("esc") }

// Mouse is a mouse event in dialog-local cells (0,0 is the top-left cell of the
// dialog's rendered text). Wheel is -1 up, 1 down, 0 for a click.
type Mouse struct {
	X, Y  int
	Wheel int
	// Rows is the number of rows a wheel event scrolls: tui.scroll_speed, or
	// more while tui.scroll_acceleration is on (Requirements 21.94, 21.95).
	// 0 means the view's own step.
	Rows int
	// Release is true for the release that ends a click: the left button went
	// down and up on the same cell, with no drag and no text selection. A press
	// is delivered with Release false.
	Release bool
}

// Result is what a dialog reports after a key or mouse event.
type Result struct {
	// Done is true when the dialog wants to close.
	Done bool
	// Accepted is true when the user confirmed; false on cancel.
	Accepted bool
	// Value is the outcome: the selected item ID (Select), the typed text
	// (Prompt) or a bool (Confirm).
	Value any
}

// Dialog is one entry of the dialog stack.
type Dialog interface {
	// Key handles a key press. The dialog consumes every key.
	Key(k Key) Result
	// Render returns the dialog as plain lines no wider than w and no taller than h.
	Render(w, h int) []string
}

// MouseHandler is implemented by dialogs that react to the mouse.
type MouseHandler interface {
	Mouse(m Mouse) Result
}

// Fuzzy matches query as a case-insensitive subsequence of text. A higher score
// is a better match; consecutive runs and word starts score higher.
func Fuzzy(query, text string) (score int, ok bool) {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	if len(q) == 0 {
		return 0, true
	}
	t := []rune(strings.ToLower(text))
	qi, prev := 0, -2
	for i, r := range t {
		if qi < len(q) && r == q[qi] {
			score += 1
			if i == prev+1 {
				score += 3
			}
			if i == 0 || t[i-1] == ' ' || t[i-1] == '/' || t[i-1] == '-' || t[i-1] == '_' {
				score += 2
			}
			prev = i
			qi++
		}
	}
	if qi < len(q) {
		return 0, false
	}
	// Prefer shorter texts at equal match quality.
	return score*100 - len(t), true
}

const reverse = "\x1b[7m"
const reset = "\x1b[0m"

// fit truncates s to w cells and pads it with spaces to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = render.Truncate(s, w)
	if n := render.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// selected renders a highlighted row.
func selected(s string, w int) string { return reverse + fit(s, w) + reset }

// frame draws a title line, a body and a footer hint inside w x h.
func frame(title string, body []string, hint string, w, h int) []string {
	out := make([]string, 0, h)
	out = append(out, render.Bold+fit(title, w)+render.Reset)
	room := h - 2
	if room < 0 {
		room = 0
	}
	if len(body) > room {
		body = body[:room]
	}
	out = append(out, body...)
	if hint != "" && len(out) < h {
		out = append(out, fit(hint, w))
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}
