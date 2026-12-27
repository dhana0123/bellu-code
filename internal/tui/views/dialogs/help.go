package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Help is the Help dialog (Requirement 6.1, 6.2): the title "Help", the close
// label "esc/enter", a line that names the Command_Palette chord, and the
// Migration_Note below it. The note scrolls. The palette row "Show migration
// note" opens the same dialog with only the note (Requirement 3.6).
type Help struct {
	palette  string
	rows     []keys.MigrationRow
	noteOnly bool
	top      int
	room     int // body rows of the last render, for paging
	total    int // body lines of the last render
}

// NewHelp creates the help dialog.
func NewHelp(res keys.Resolved) *Help {
	return &Help{palette: res.Display(keys.ActPalette), rows: keys.Migration()}
}

// NewMigrationNote creates the dialog that shows only the Migration_Note.
func NewMigrationNote(res keys.Resolved) *Help {
	h := NewHelp(res)
	h.noteOnly = true
	return h
}

// HelpText is the line that points to the Command_Palette chord.
func HelpText(palette string) string {
	if palette == "" {
		palette = "the command palette action"
	}
	return "Press " + palette + " to see all available actions and commands in any context."
}

// Lines returns the body at width w: the help text (not in the note-only
// dialog), then the Migration_Note.
func (h *Help) Lines(w int) []string {
	var out []string
	if !h.noteOnly {
		out = append(out, render.Wrap(HelpText(h.palette), w)...)
		out = append(out, "")
	}
	if h.noteOnly {
		out = append(out, "Default keys that changed:")
	} else {
		out = append(out, "Migration note: default keys that changed")
	}
	if len(h.rows) == 0 {
		return append(out, "No default key changed.")
	}
	for _, r := range h.rows {
		out = append(out, indentWrap(r.Title+": "+r.OldText()+" → "+r.NewText(), w)...)
		if len(r.Now) > 0 {
			for _, l := range render.Wrap(strings.Join(r.Now, "; "), max(w-2, 1)) {
				out = append(out, "  "+l)
			}
		}
	}
	return out
}

// indentWrap wraps s at w cells and indents the lines after the first by two.
func indentWrap(s string, w int) []string {
	lines := render.Wrap(s, w)
	for i := 1; i < len(lines); i++ {
		lines[i] = "  " + lines[i]
	}
	return lines
}

func (h *Help) scroll(by int) {
	h.top += by
	if limit := h.total - h.room; h.top > limit {
		h.top = limit
	}
	if h.top < 0 {
		h.top = 0
	}
}

// Key implements Dialog.
func (h *Help) Key(k Key) Result {
	switch {
	case k.Cancel() || k.Is("enter"):
		return Result{Done: true, Accepted: k.Is("enter")}
	case k.Is("up") || k.Is("k"):
		h.scroll(-1)
	case k.Is("down") || k.Is("j"):
		h.scroll(1)
	case k.Is("pgup"):
		h.scroll(-max(h.room, 1))
	case k.Is("pgdn"):
		h.scroll(max(h.room, 1))
	case k.Is("home"):
		h.top = 0
	case k.Is("end"):
		h.top = 1 << 30
		h.scroll(0)
	}
	return Result{}
}

// Mouse implements MouseHandler: the wheel scrolls.
func (h *Help) Mouse(m Mouse) Result {
	if m.Wheel != 0 {
		step := m.Rows
		if step <= 0 {
			step = 3
		}
		h.scroll(m.Wheel * step)
	}
	return Result{}
}

// Render implements Dialog.
func (h *Help) Render(w, hh int) []string {
	title, hint := "Help", "enter ok"
	if h.noteOnly {
		title = "Migration note"
	}
	close := "esc/enter"
	gap := w - render.Width(title) - render.Width(close)
	head := title
	if gap >= 1 {
		head += strings.Repeat(" ", gap) + close
	}
	lines := h.Lines(w)
	h.room, h.total = max(hh-2, 0), len(lines)
	h.scroll(0)
	end := min(h.top+h.room, len(lines))
	if len(lines) > h.room {
		hint = "up/down scroll  enter ok"
	}
	return frame(head, lines[h.top:end], hint, w, hh)
}
