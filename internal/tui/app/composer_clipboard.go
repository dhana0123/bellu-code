package app

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// composerClipboardKey runs select all (ctrl+a), copy (ctrl+c) and cut
// (ctrl+x) in the Composer, as in an editor. ctrl+c and ctrl+x keep their
// other meanings (clear or exit, the leader) unless text is selected; ctrl+a
// selects only when there is text. It reports whether it handled k.
func (m *Model) composerClipboardKey(q *queue, k dialogs.Key) bool {
	if m.comp == nil || m.mach.IsArmed() {
		return false
	}
	if kind := m.st.Route.Kind; kind != store.RouteHome && kind != store.RouteSession {
		return false
	}
	switch {
	case k.Is("ctrl+a"):
		if m.comp.Len() == 0 {
			return false
		}
		m.comp.SelectAll()
		return true
	case k.Is("ctrl+c"), k.Is("ctrl+x"):
		if !m.comp.HasSelection() {
			return false
		}
		text := m.comp.SelectedExpanded()
		if err := CopyText(text); err != nil {
			q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not copy: " + err.Error()), At: m.nowMS()})
			return true
		}
		label := "Copied"
		if k.Is("ctrl+x") {
			before := m.comp.Text()
			m.comp.CutSelection()
			m.noteComposer(q, before)
			label = "Cut"
		} else {
			m.comp.ClearSelection()
		}
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastSuccess, Text: label, At: m.nowMS()})
		return true
	}
	return false
}
