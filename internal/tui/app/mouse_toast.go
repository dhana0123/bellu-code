package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func init() {
	RegisterMsgHandler("mouse_toast", 10, mouseToast)
}

// toastMark is the symbol that starts a toast line.
var toastMark = map[store.ToastLevel]string{
	store.ToastInfo: "i ", store.ToastSuccess: "+ ", store.ToastWarning: "! ", store.ToastError: "x ",
}

// toastLine is the text overlayToasts draws for ts in a row w cells wide.
func toastLine(ts store.Toast, w int) string {
	return layoutToast(ts, w).plain
}

// toastAt returns the toast drawn at a screen cell. Toasts are right aligned,
// so only the cells of the text count.
func (m *Model) toastAt(x, y int) (store.Toast, bool) {
	lay := m.layout()
	t := lay.Toasts
	if t.H == 0 || y < t.Y || y >= t.Y+t.H || x < t.X || x >= t.X+t.W {
		return store.Toast{}, false
	}
	toasts := visibleToasts(m.st.Toasts)
	if len(toasts) > t.H {
		toasts = toasts[len(toasts)-t.H:]
	}
	i := y - t.Y
	if i >= len(toasts) {
		return store.Toast{}, false
	}
	if x < t.X+t.W-render.Width(toastLine(toasts[i], t.W)) {
		return store.Toast{}, false
	}
	return toasts[i], true
}

// mouseToast dismisses the toast under a left click, an error toast too. The
// toasts below it keep their order (Requirement 21.101). A Dialog does not
// stop it: toasts are drawn over the Dialog.
func mouseToast(m *Model, _ Env, msg any) (Outcome, bool) {
	c, ok := msg.(tea.MouseClickMsg)
	if !ok || !m.mouseEnabled() {
		return Outcome{}, false
	}
	mm := tea.Mouse(c)
	if mm.Button != tea.MouseLeft {
		return Outcome{}, false
	}
	toast, hit := m.toastAt(mm.X, mm.Y)
	if !hit {
		return Outcome{}, false
	}
	// A click on a button runs its action, which dismisses the toast too
	// (Requirement 21.82).
	t := m.layout().Toasts
	left := t.X + t.W - render.Width(toastLine(toast, t.W))
	if i := toastButtonAt(toast, t.W, left, mm.X); i >= 0 {
		return Outcome{Msgs: []any{RunToastAction{ID: toast.ID, Index: i}}}, true
	}
	return Outcome{Msgs: []any{store.ToastExpired{ID: toast.ID}}}, true
}

// unavailableAction answers an action of the reference TUI that Bellu Code does
// not provide with an info toast (Requirement 21.99).
func (m *Model) unavailableAction(q *queue, a keys.Action) bool {
	if !keys.Unavailable(a) {
		return false
	}
	m.toast(q, store.ToastInfo, keys.UnavailableText(a))
	return true
}
