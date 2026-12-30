package session

import (
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Entry points of the Shell_Output_Dialog from the Timeline (Requirements 21.70
// to 21.72): the `View shell output` item of the message actions, Enter on the
// selected message and a click on a shell tool row. A call that ran in the
// background opens the dialog on its shell id and polls the Core. Any other
// shell call has no record in the Core and no other operation reads its output,
// so the dialog shows the output the tool call carries, once.

// shellDialogItem is the id of the message-actions item.
const shellDialogItem = "shell"

// shellDialog returns the dialog of a shell tool call. ok is false for a part
// that is not a shell call.
func shellDialog(p wire.Part) (store.DialogState, bool) {
	tv, ok := tools.ViewOf(p)
	if !ok || tools.Canonical(tv.Tool) != "shell" {
		return store.DialogState{}, false
	}
	cmd, _ := tv.Input["command"].(string)
	if id := shellID(tv); id != "" {
		return store.DialogState{Kind: dialogs.KindShellOutput, Args: map[string]string{"id": id, "command": cmd}}, true
	}
	out := tv.Output
	if out == "" {
		out = tv.Error
	}
	status, exit := "exited", ""
	switch tv.Status {
	case "error", "failed":
		status = "failed"
	case "pending", "running", "streaming":
		status = "running"
	}
	for _, k := range []string{"exit", "exitCode", "exit_code"} {
		if f, ok := tv.Metadata[k].(float64); ok {
			exit = strconv.Itoa(int(f))
			break
		}
	}
	if tv.Metadata["interrupted"] == true {
		status = "killed"
	}
	return store.DialogState{Kind: dialogs.KindShellOutput, Args: map[string]string{
		dialogs.ShellStaticArg: "1", "command": cmd, "output": out, "status": status, "exit": exit}}, true
}

// messageShell returns the dialog of the last shell call of a message.
func messageShell(m *store.MessageState) (store.DialogState, bool) {
	if m == nil {
		return store.DialogState{}, false
	}
	for i := len(m.Parts) - 1; i >= 0; i-- {
		if d, ok := shellDialog(m.Parts[i].Part); ok {
			return d, true
		}
	}
	return store.DialogState{}, false
}

func openDialog(d store.DialogState) app.Outcome {
	return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: d}}}
}

// enterOnShell opens the dialog for Enter while a message is selected, the
// composer is empty and the message has a shell call. It reports false when
// Enter keeps its other meaning.
func (v *View) enterOnShell(env app.Env, id string, s *sessState) (app.Outcome, bool) {
	in := v.input(env)
	if in == nil || in.Expand() != "" || len(in.PendingAttachments()) > 0 {
		return app.Outcome{}, false
	}
	ss := env.State.Sessions[id]
	if ss == nil || s.selected < 0 {
		return app.Outcome{}, false
	}
	ms := ss.OrderedMessages()
	if s.selected >= len(ms) {
		return app.Outcome{}, false
	}
	d, ok := messageShell(ms[s.selected])
	if !ok {
		return app.Outcome{}, false
	}
	return openDialog(d), true
}

// timelineClick selects the message of the clicked row and, when the row is a
// shell tool call, opens its output. x and y are cells of the route body.
func (v *View) timelineClick(env app.Env, m dialogs.Mouse) app.Outcome {
	id := routeID(env)
	s := v.sess(id)
	x, y := m.X-v.mainX-s.tlX, m.Y-s.tlY
	if s.layout == nil || s.tlH <= 0 || x < 0 || x >= s.viewW || y < 0 || y >= s.tlH {
		return app.Outcome{}
	}
	i, ok := s.layout.RowAt(s.layout.Offset(s.scroll, max(s.viewport, 1)) + y)
	if !ok || i >= len(s.rows) {
		return app.Outcome{}
	}
	row := s.rows[i]
	ss := env.State.Sessions[id]
	if ss == nil {
		return app.Outcome{}
	}
	// A subagent notice row opens the child session on the release of a click
	// (Requirement 22.27), so a drag that starts on it only selects text.
	if sid, ok := timeline.NoticeTarget(row); ok {
		if !m.Release {
			return app.Outcome{}
		}
		return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: sid}}}}
	}
	// An image attachment row opens the Media_Gallery at that item, also on release.
	if row.Kind == timeline.RowAttachment && len(row.Parts) == 1 {
		if !m.Release {
			return app.Outcome{}
		}
		if a, ok := timeline.AttachmentOf(row.Parts[0]); ok && a.Image() {
			if i := dialogs.GalleryIndexOf(env.State, id, row.MessageID, row.PartID); i >= 0 {
				return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{
					Kind: dialogs.KindGallery, Args: map[string]string{"session_id": id, "index": strconv.Itoa(i)}}}}}
			}
		}
		return app.Outcome{}
	}
	if m.Release {
		return app.Outcome{}
	}
	if row.Kind != timeline.RowTool || len(row.Parts) == 0 {
		return app.Outcome{}
	}
	if d, ok := shellDialog(row.Parts[0]); ok {
		// The shell call's message is selected, so Enter opens it again.
		for n, msg := range ss.OrderedMessages() {
			if msg.Meta.ID == row.MessageID {
				s.selected = n
			}
		}
		return openDialog(d)
	}
	return app.Outcome{}
}

// sessionMessage returns a message of a session, nil when either is unknown.
func sessionMessage(ss *store.SessionState, id string) *store.MessageState {
	if ss == nil {
		return nil
	}
	return ss.Messages[id]
}
