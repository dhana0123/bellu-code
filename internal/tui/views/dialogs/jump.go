package dialogs

import (
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindJump is the dialog kind of the jump-to-message dialog. It is opened for
// the session of the current route.
const KindJump store.DialogKind = "jump"

// Jump is the result value of the jump dialog. The Session_View scrolls the
// Timeline to the message and applies it to its scroll state.
type Jump struct {
	SessionID string
	MessageID string
}

// JumpRow is one message of the jump list.
type JumpRow struct {
	ID      string
	Role    string
	Snippet string
	At      int64 // unix milliseconds, 0 when unknown
}

// JumpRows lists the messages of a session in timeline order. The snippet is
// the first non-empty line of the message text, or "(no text)".
func JumpRows(st store.State, sessionID string) []JumpRow {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return nil
	}
	var out []JumpRow
	for _, id := range ss.Order {
		ms := ss.Messages[id]
		if ms == nil {
			continue
		}
		r := JumpRow{ID: id, Role: ms.Meta.Role}
		var texts []string
		for _, p := range ms.Parts {
			if r.At == 0 || (p.Part.TimeCreated > 0 && p.Part.TimeCreated < r.At) {
				r.At = p.Part.TimeCreated
			}
			if p.Part.Type == "text" {
				texts = append(texts, p.Part.Text())
			}
		}
		r.Snippet = snippet(strings.Join(texts, "\n"))
		out = append(out, r)
	}
	return out
}

func snippet(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return "(no text)"
}

// JumpDialog lists the messages of one session with role, snippet and age, and
// filters them by role or text. Enter closes it with a Jump result.
type JumpDialog struct {
	list    pickList
	session string
}

// NewJumpDialog creates the dialog. The cursor starts on the last message.
func NewJumpDialog(sessionID string, rows []JumpRow, now time.Time) *JumpDialog {
	d := &JumpDialog{session: sessionID}
	d.list.Empty = "No messages"
	lr := make([]listRow, 0, len(rows))
	for _, r := range rows {
		role := r.Role
		if role == "" {
			role = "message"
		}
		lr = append(lr, listRow{ID: r.ID, Title: role + ": " + r.Snippet, Hint: sessionAge(now, r.At),
			Fields: []string{role, r.Snippet}})
	}
	d.list.setRows(lr)
	d.list.cursor = clamp(len(lr)-1, 0, len(lr)-1)
	return d
}

// IDs returns the ids of the visible rows in order.
func (d *JumpDialog) IDs() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Filter returns the search text.
func (d *JumpDialog) Filter() string { return d.list.filter }

// Key implements Dialog.
func (d *JumpDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: Jump{SessionID: d.session, MessageID: r.ID}}
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *JumpDialog) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: Jump{SessionID: d.session, MessageID: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *JumpDialog) Render(w, h int) []string {
	return frame("Jump to message", d.list.lines(w, h-2), "enter jump  esc cancel", w, h)
}
