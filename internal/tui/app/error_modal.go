package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Errors are drawn as one card in the middle of the screen (a modal): the
// newest error in readable words, with a count of the others, rather than a
// stack of raw error toasts over the Composer. The toasts stay in the state;
// esc or a click closes the card and dismisses them.

// ReadableError turns an error that carries the Core's JSON body, such as
// `{"_tag":"InvalidRequestError","message":"invalid reason: required for
// ignored"} (POST /api/... 400)`, into its message and the request:
// `invalid reason: required for ignored` and `POST /api/... 400` on the next
// line. Other text is returned as it is.
func ReadableError(text string) string {
	t := strings.TrimSpace(text)
	i := strings.Index(t, "{")
	if i < 0 {
		return text
	}
	var body struct {
		Message string `json:"message"`
	}
	dec := json.NewDecoder(strings.NewReader(t[i:]))
	if dec.Decode(&body) != nil || body.Message == "" {
		return text
	}
	msg := strings.TrimSpace(strings.TrimSpace(t[:i]) + " " + body.Message)
	if rest := strings.TrimSpace(t[i+int(dec.InputOffset()):]); rest != "" {
		msg += "\n" + strings.TrimSuffix(strings.TrimPrefix(rest, "("), ")")
	}
	return msg
}

// visibleToasts are the toasts drawn at the bottom: every toast but the
// errors without buttons, which the error card shows.
func visibleToasts(list []store.Toast) []store.Toast {
	var out []store.Toast
	for _, t := range list {
		if t.Level != store.ToastError || len(t.Actions) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// cardErrors are the errors the error card shows, oldest first.
func cardErrors(list []store.Toast) []store.Toast {
	var out []store.Toast
	for _, t := range list {
		if t.Level == store.ToastError && len(t.Actions) == 0 {
			out = append(out, t)
		}
	}
	return out
}

// errorCardRect is where the error card is drawn in a body w x h, and its
// lines; ok is false when there is no error to show.
func (m *Model) errorCard(w, h int) (r Rect, lines []string, ok bool) {
	errs := cardErrors(m.st.Toasts)
	// An open dialog keeps the screen; the card shows once it closes.
	if len(errs) == 0 || len(m.live) > 0 || w < 20 || h < 6 {
		return Rect{}, nil, false
	}
	cw := min(w-4, 72)
	inner := cw - 4
	text := ReadableError(errs[len(errs)-1].Text)
	for _, para := range strings.Split(text, "\n") {
		lines = append(lines, render.Wrap(para, inner)...)
	}
	if len(lines) > 6 {
		lines = append(lines[:5], "…")
	}
	foot := "esc or click to close"
	if n := len(errs) - 1; n > 0 {
		foot = strconv.Itoa(n) + " more · " + foot
	}
	lines = append(lines, "", foot)
	ch := len(lines) + 3 // title row and the two edges
	// In the upper third, so the Composer and what is typed stay in sight.
	return Rect{X: (w - cw) / 2, Y: max((h-ch)/3, 0), W: cw, H: ch}, lines, true
}

// overlayErrorCard draws the error card in the body rows, as a gray modal
// card with an error-colored bar: the title, the message and the close hint.
func (m *Model) overlayErrorCard(rows []string, lay Layout) {
	r, lines, ok := m.errorCard(lay.Body.W, lay.Body.H)
	if !ok || r.Y+r.H > len(rows) {
		return
	}
	c, hasBG := dialogs.ModalBG(m.st.Theme.Colors, m.st.Theme.Mode == "light")
	put := func(y int, s string) {
		rows[r.Y+y] = spaces(r.X) + padTo(s, r.W) + spaces(lay.Body.W-r.X-r.W)
	}
	if !hasBG || m.getenv != nil && theme.NoColor(m.getenv) {
		put(0, "╭"+strings.Repeat("─", r.W-2)+"╮")
		put(1, "│ "+padTo("x Error", r.W-4)+" │")
		for i, l := range lines {
			put(2+i, "│ "+padTo(l, r.W-4)+" │")
		}
		put(r.H-1, "╰"+strings.Repeat("─", r.W-2)+"╯")
		return
	}
	bg, fg := render.BG(c.R, c.G, c.B), render.FG(c.R, c.G, c.B)
	bar := m.tokenSeq("error", false) + "▌" + render.Reset
	errFG, weak := m.tokenSeq("error", false), m.tokenSeq("text-weak", false)
	row := func(text, color string) string {
		return bar + bg + " " + color + padTo(text, r.W-3) + render.Reset
	}
	put(0, fg+strings.Repeat("▄", r.W)+render.Reset)
	put(1, row("x Error", render.Bold+errFG))
	for i, l := range lines {
		color := m.tokenSeq("text-strong", false)
		if i == len(lines)-1 {
			color = weak
		}
		put(2+i, row(l, color))
	}
	put(r.H-1, fg+strings.Repeat("▀", r.W)+render.Reset)
}

// dismissErrors closes the error card: every error toast it shows.
func (m *Model) dismissErrors(q *queue) bool {
	errs := cardErrors(m.st.Toasts)
	for _, t := range errs {
		q.msgs = append(q.msgs, store.ToastExpired{ID: t.ID})
	}
	return len(errs) > 0
}
