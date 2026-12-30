package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Actions of the message dialog (Requirement 4.11).
const (
	MsgCopy   = "copy"
	MsgRevert = "revert"
	MsgFork   = "fork"
	MsgRaw    = "raw"
)

// MessageActions offers copy, revert to this message, fork from this message and
// view raw content for one message. Choosing one closes the dialog with a
// MessageAction value that names the session and the message, so the action runs
// on that message only.
type MessageActions struct {
	sel       *Select
	sessionID string
	messageID string
}

// NewMessageActions creates the dialog for one message.
func NewMessageActions(sessionID, messageID string) *MessageActions {
	return &MessageActions{
		sel: NewSelect("Message actions", []Item{
			{ID: MsgCopy, Title: "Copy message"},
			{ID: MsgRevert, Title: "Revert to this message"},
			{ID: MsgFork, Title: "Fork from this message"},
			{ID: MsgRaw, Title: "View raw content"},
		}),
		sessionID: sessionID,
		messageID: messageID,
	}
}

func (m *MessageActions) wrap(r Result) Result {
	if r.Done && r.Accepted {
		if id, ok := r.Value.(string); ok {
			r.Value = MessageAction{Action: id, SessionID: m.sessionID, MessageID: m.messageID}
		}
	}
	return r
}

// Key implements Dialog.
func (m *MessageActions) Key(k Key) Result { return m.wrap(m.sel.Key(k)) }

// Mouse implements MouseHandler.
func (m *MessageActions) Mouse(ev Mouse) Result { return m.wrap(m.sel.Mouse(ev)) }

// Render implements Dialog.
func (m *MessageActions) Render(w, h int) []string { return m.sel.Render(w, h) }

// Viewer shows a block of text that scrolls. The raw content of a message uses it.
type Viewer struct {
	Title string
	text  string
	top   int
	rows  int
}

// NewViewer creates a Viewer.
func NewViewer(title, text string) *Viewer { return &Viewer{Title: title, text: text} }

// Key implements Dialog.
func (v *Viewer) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"):
		return Result{Done: true, Accepted: k.Is("enter")}
	case k.Is("up"):
		v.top--
	case k.Is("down"):
		v.top++
	case k.Is("pgup"):
		v.top -= maxInt(v.rows, 1)
	case k.Is("pgdn"):
		v.top += maxInt(v.rows, 1)
	case k.Is("home"):
		v.top = 0
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (v *Viewer) Mouse(m Mouse) Result {
	v.top += m.Wheel
	return Result{}
}

// Render implements Dialog.
func (v *Viewer) Render(w, h int) []string {
	var all []string
	for _, l := range strings.Split(v.text, "\n") {
		all = append(all, render.Wrap(l, w)...)
	}
	v.rows = maxInt(h-2, 1)
	if v.top > len(all)-v.rows {
		v.top = len(all) - v.rows
	}
	if v.top < 0 {
		v.top = 0
	}
	end := v.top + v.rows
	if end > len(all) {
		end = len(all)
	}
	body := make([]string, 0, end-v.top)
	for _, l := range all[v.top:end] {
		body = append(body, fit(l, w))
	}
	return frame(v.Title, body, "up/down scroll  esc close", w, h)
}
