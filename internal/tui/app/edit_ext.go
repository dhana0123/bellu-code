package app

import (
	"runtime"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/term"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// EditRequest asks the root to open the external editor (Requirement 5.8) on
// Text and to report the result as an EditResult with the same Tag. Pages send
// it as an Outcome message; the composer keeps its own editing path.
type EditRequest struct{ Tag, Text string }

// EditResult is the answer to an EditRequest. Text is what the editor saved,
// Err the cause when the editor could not run.
type EditResult struct {
	Tag, Text string
	Err       error
}

// editTags remembers the tag of the edit that is running for a model. One
// editor runs at a time, so one entry per model is enough.
var editTags sync.Map // *Model -> string

// beginEdit starts the editor for r, or reports the missing editor at once.
func (m *Model) beginEdit(q *queue, r EditRequest) {
	if !term.HasEditor(m.getenv, runtime.GOOS) && m.editFn == nil {
		q.msgs = append(q.msgs,
			store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not open the editor: " + ErrNoEditor.Error()), At: m.nowMS()},
			EditResult{Tag: r.Tag, Err: ErrNoEditor})
		return
	}
	editTags.Store(m, r.Tag)
	text := r.Text
	q.cmds = append(q.cmds, command{edit: &text})
}

// editReturn turns the end of a page edit into an EditResult. It reports false
// when the editor was not started by a page, so the composer handles it.
func (m *Model) editReturn(q *queue, d editDone) bool {
	tag, ok := editTags.LoadAndDelete(m)
	if !ok {
		return false
	}
	q.msgs = append(q.msgs, EditResult{Tag: tag.(string), Text: d.text, Err: d.err})
	return true
}
