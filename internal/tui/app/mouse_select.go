package app

import (
	"os"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// selection is a drag over a pane. Cells are screen cells; the drag stays
// inside rect, the Timeline.
type selection struct {
	active   bool // the left button is down
	dragged  bool // the pointer left the cell where the button went down
	shown    bool // the highlight is drawn
	from, to render.Pos
	rect     Rect
}

// CopyText puts text on the clipboard. Tests replace it.
var CopyText = func(text string) error {
	_, err := term.Copy(term.ClipboardEnv{Out: os.Stdout, Getenv: os.Getenv, GOOS: runtime.GOOS}, text)
	return err
}

func init() {
	RegisterMsgHandler("mouse_select", 20, mouseSelect)
}

// mouseEnabled reports whether mouse events reach the views (Requirement 12.11).
func (m *Model) mouseEnabled() bool { return m.st.Prefs.Mouse && !m.size().Show() }

// mouseSelect starts, extends and ends the drag selection of the Timeline
// (Requirement 21.90). The press is passed on, so a click still reaches the
// view; motion and release are consumed while a drag is active.
func mouseSelect(m *Model, _ Env, msg any) (Outcome, bool) {
	if !m.mouseEnabled() {
		return Outcome{}, false
	}
	s := &m.mx.sel
	switch v := msg.(type) {
	case tea.KeyPressMsg:
		s.shown = false // the highlight ends with the next key
		return Outcome{}, false
	case tea.MouseClickMsg:
		mm := tea.Mouse(v)
		if mm.Button != tea.MouseLeft {
			return Outcome{}, false
		}
		*s = selection{}
		if len(m.live) > 0 {
			return Outcome{}, false
		}
		if p, ok := m.paneAt(m.layout(), mm.X, mm.Y); ok && p.Pane == PaneTimeline {
			*s = selection{active: true, from: render.Pos{Row: mm.Y, Col: mm.X}, to: render.Pos{Row: mm.Y, Col: mm.X}, rect: p.Rect}
		}
		return Outcome{}, false
	case tea.MouseMotionMsg:
		mm := tea.Mouse(v)
		if !s.active || mm.Button != tea.MouseLeft {
			return Outcome{}, false
		}
		to := render.Pos{Row: clampInt(mm.Y, s.rect.Y, s.rect.Y+s.rect.H-1), Col: clampInt(mm.X, s.rect.X, s.rect.X+s.rect.W-1)}
		s.to = to
		if to != s.from {
			s.dragged, s.shown = true, true
		}
		return Outcome{}, true
	case tea.MouseReleaseMsg:
		if !s.active {
			return Outcome{}, false
		}
		s.active = false
		if !s.dragged {
			return Outcome{}, false
		}
		return m.copySelection(), true
	}
	return Outcome{}, false
}

func clampInt(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// selectionGrid cuts the pane out of the screen rows. Each row's Lead covers
// the border glyphs at its left and the space after them (the gutter bar of a
// message); positions in the grid are relative to the pane.
func selectionGrid(screen []string, r Rect) render.Grid {
	var g render.Grid
	for y := r.Y; y < r.Y+r.H; y++ {
		text := ""
		if y >= 0 && y < len(screen) {
			text = render.Crop(screen[y], r.X, r.X+r.W)
		}
		g = append(g, render.GridRow{Text: text, Lead: render.DecorationWidth(text)})
	}
	return g
}

// selectedText returns the text under the selection.
func (m *Model) selectedText() string {
	s := m.mx.sel
	// The route rows, before the dialog, toast, which-key and focus overlays,
	// so only what the view drew can be copied.
	lay := m.layout()
	screen := m.bodyRows(lay)
	g := selectionGrid(screen, s.rect)
	rel := func(p render.Pos) render.Pos { return render.Pos{Row: p.Row - s.rect.Y, Col: p.Col - s.rect.X} }
	return render.SelectionText(g, rel(s.from), rel(s.to))
}

// copySelection copies the selected text and shows the Copied toast (Requirement
// 21.90). An empty selection copies nothing.
func (m *Model) copySelection() Outcome {
	text := m.selectedText()
	if strings.TrimSpace(text) == "" {
		m.mx.sel = selection{}
		return Outcome{}
	}
	if err := CopyText(text); err != nil {
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not copy: " + err.Error()), At: m.nowMS()}}}
	}
	return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastSuccess, Text: "Copied", At: m.nowMS()}}}
}

// selectionOverlay highlights the dragged cells with the `border-weak-base`
// token as background. NO_COLOR falls back to reverse video.
func (m *Model) selectionOverlay(rows []string, lay Layout) {
	s := m.mx.sel
	if !s.shown || len(m.live) > 0 {
		return
	}
	on, off := m.tokenSeq("border-weak-base", true), "\x1b[49m"
	if on == "" {
		on, off = render.Rev, "\x1b[27m"
	}
	from, to := s.from, s.to
	if to.Row < from.Row || (to.Row == from.Row && to.Col < from.Col) {
		from, to = to, from
	}
	for y := from.Row; y <= to.Row; y++ {
		i := y - lay.Body.Y
		if i < 0 || i >= len(rows) {
			continue
		}
		lo, hi := s.rect.X, s.rect.X+s.rect.W
		if y == from.Row {
			lo = from.Col
		}
		if y == to.Row {
			hi = to.Col + 1
		}
		rows[i] = render.Highlight(rows[i], lo, hi, on, off)
	}
}

// wheelRows returns the rows to scroll for a wheel event now and records it in
// the burst. With tui.scroll_acceleration off it is tui.scroll_speed; with it on
// the count grows with the events of one burst (Requirements 21.94, 21.95).
func (m *Model) wheelRows() int {
	now := m.now()
	rows, n := keys.WheelStep(m.mx.wheelPrev, now, m.mx.wheelN, m.st.Prefs.ScrollSpeed, m.st.Prefs.ScrollAcceleration())
	m.mx.wheelPrev, m.mx.wheelN = now, n
	return rows
}

// dialogWheel gives a wheel event to a Dialog. With acceleration on, a burst
// repeats the event rows times, so a list moves rows items; with it off the
// Dialog gets the event once and keeps its own step.
func (m *Model) dialogWheel(q *queue, mh dialogs.MouseHandler, ev dialogs.Mouse) {
	n := 1
	if m.st.Prefs.ScrollAcceleration() && ev.Rows > 1 {
		n = ev.Rows
	}
	for i := 0; i < n && len(m.live) > 0; i++ {
		res := mh.Mouse(ev)
		m.dialogResult(q, res)
		if res.Done {
			return
		}
	}
}
