package dialogs

import (
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindFork is the dialog kind of the Fork Dialog (Requirement 21.67). Args:
// session_id (the open session when empty).
const KindFork store.DialogKind = "fork"

// ForkFullSession is the id of the first row, which forks the whole session.
const ForkFullSession = ""

// ForkRow is one user message of the Fork Dialog.
type ForkRow struct {
	ID    string
	First string // first line of the text
	Text  string // the whole text, restored into the Composer of the fork
	At    int64
}

// ForkPicked reports the entry chosen in the Fork Dialog. MessageID is empty
// for the full session. Text is the text of the selected user message.
type ForkPicked struct {
	SessionID string
	MessageID string
	Text      string
}

// ForkRows lists the user messages of a session that a staged revert does not
// hide, newest first (Requirement 21.67). The messages from the reverted one
// on are hidden.
func ForkRows(st store.State, sessionID string) []ForkRow {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return nil
	}
	order := ss.Order
	if ss.Reverted != nil && ss.Reverted.MessageID != "" {
		for i, id := range order {
			if id == ss.Reverted.MessageID {
				order = order[:i]
				break
			}
		}
	}
	var out []ForkRow
	for i := len(order) - 1; i >= 0; i-- {
		ms := ss.Messages[order[i]]
		if ms == nil || ms.Meta.Role != "user" {
			continue
		}
		r := ForkRow{ID: order[i], At: ms.Meta.TimeCreated}
		var texts []string
		for _, p := range ms.Parts {
			if p.Part.Type == "text" {
				texts = append(texts, p.Part.Text())
			}
		}
		r.Text = strings.Join(texts, "\n")
		r.First = snippet(r.Text)
		if r.At == 0 && len(ms.Parts) > 0 {
			r.At = ms.Parts[0].Part.TimeCreated
		}
		out = append(out, r)
	}
	return out
}

// ForkDialog lists `Full session` and then the user messages, newest first.
type ForkDialog struct {
	list    pickList
	session string
	rows    map[string]ForkRow
}

// NewForkDialog builds the dialog for a session.
func NewForkDialog(st store.State, sessionID string, now time.Time) *ForkDialog {
	d := &ForkDialog{session: sessionID, rows: map[string]ForkRow{}}
	rows := []listRow{{ID: ForkFullSession, Title: "Full session", Fields: []string{"Full session"}}}
	for _, r := range ForkRows(st, sessionID) {
		d.rows[r.ID] = r
		rows = append(rows, listRow{ID: r.ID, Title: r.First, Hint: sessionAge(now, r.At), Fields: []string{r.First}})
	}
	d.list.Empty = "No messages"
	d.list.setRows(rows)
	return d
}

func (d *ForkDialog) pick(r listRow) Result {
	p := ForkPicked{SessionID: d.session, MessageID: r.ID}
	if r.ID != ForkFullSession {
		p.Text = d.rows[r.ID].Text
	}
	return Result{Done: true, Accepted: true, Value: p}
}

// Key implements Dialog.
func (d *ForkDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return d.pick(r)
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *ForkDialog) Mouse(m Mouse) Result {
	if r, ok := d.list.mouse(m); ok {
		return d.pick(r)
	}
	return Result{}
}

// Render implements Dialog.
func (d *ForkDialog) Render(w, h int) []string {
	return frame("Fork session", d.list.lines(w, h-2), "enter fork  esc cancel", w, h)
}

// EffFork asks the app to fork a session. Args: session_id, message_id, text.
// The result is the new session opened with the text in its Composer, and a
// toast; a failure shows an error toast (Requirements 21.68, 21.69).
const EffFork store.EffectKind = "dlg21_fork"

func init() {
	Register(KindFork, func(env Env, d store.DialogState) *Entry {
		id := d.Args["session_id"]
		if id == "" {
			id = env.State.Route.SessionID
		}
		if id == "" {
			return nil
		}
		return &Entry{Dialog: NewForkDialog(env.State, id, env.Now), Done: func(_ Env, r Result) Followup {
			p, ok := r.Value.(ForkPicked)
			if !ok || !r.Accepted {
				return Followup{}
			}
			return Followup{Effects: []store.Effect{store.NewEffect(EffFork,
				"session_id", p.SessionID, "message_id", p.MessageID, "text", p.Text)}}
		}}
	})
}
