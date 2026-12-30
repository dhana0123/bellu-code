package app

import "github.com/dhana0123/bellu-code/internal/tui/store"

// Rect is a cell rectangle.
type Rect struct{ X, Y, W, H int }

// Layout is the screen split for one terminal size. It is a pure function of
// the size and of the number of toasts and whether a dialog is open.
type Layout struct {
	Body   Rect
	Footer Rect
	Dialog Rect // zero when no dialog is open
	Toasts Rect // bottom rows of the body, zero when no toast shows
}

// Dialog box limits.
const (
	maxDialogW = 72
	maxDialogH = 20
)

// ComputeLayout splits a w x h screen. The footer is one row at the bottom, the
// body fills the rest, a dialog is centered in the body, and toasts take the
// last rows of the body (at most store.MaxToasts).
func ComputeLayout(w, h int, dialog bool, toasts int) Layout {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	var l Layout
	bodyH := h - 1
	if bodyH < 0 {
		bodyH = 0
	}
	l.Body = Rect{0, 0, w, bodyH}
	if h > 0 {
		l.Footer = Rect{0, h - 1, w, 1}
	}
	if dialog && w >= 6 && bodyH >= 3 {
		dw, dh := w-4, bodyH-2
		if dw > maxDialogW {
			dw = maxDialogW
		}
		if dh > maxDialogH {
			dh = maxDialogH
		}
		l.Dialog = Rect{(w - dw) / 2, (bodyH - dh) / 2, dw, dh}
	}
	if toasts > store.MaxToasts {
		toasts = store.MaxToasts
	}
	if toasts > bodyH {
		toasts = bodyH
	}
	if toasts > 0 {
		l.Toasts = Rect{0, bodyH - toasts, w, toasts}
	}
	return l
}

// layoutBody draws the route body for lay. It is the one place where the
// registered strips (layout_slots.go) wrap the route; with none registered it
// is exactly inner(lay.Body.W, lay.Body.H).
func (m *Model) layoutBody(lay Layout, inner func(w, h int) []string) []string {
	return m.composeSlots(lay.Body.W, lay.Body.H, inner)
}
