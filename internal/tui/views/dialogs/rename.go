package dialogs

import "github.com/dhana0123/bellu-code/internal/tui/store"

// Rename asks for a new session title. The title is trimmed and must hold 1 to
// 200 characters. The dialog stays open, with the typed text, while the Core
// answers; a rejection shows the reason and keeps the input (Requirements 9.5
// and 9.6).
type Rename struct {
	emitter
	prompt    *Prompt
	sessionID string
	busy      bool
}

// NewRename creates the dialog for a session with its current title.
func NewRename(sessionID, title string) *Rename {
	return &Rename{prompt: NewPrompt("Rename session", title), sessionID: sessionID}
}

// Value returns the typed title.
func (r *Rename) Value() string { return r.prompt.Value() }

// Error returns the message shown under the input, "" when none.
func (r *Rename) Error() string { return r.prompt.err }

// Busy reports whether a rename request is waiting for the Core.
func (r *Rename) Busy() bool { return r.busy }

// Key implements Dialog.
func (r *Rename) Key(k Key) Result {
	if k.Cancel() {
		return Result{Done: true}
	}
	if r.busy {
		return Result{}
	}
	if k.Is("enter") {
		title, err := store.ValidateTitle(r.prompt.Value())
		if err != nil {
			r.prompt.err = err.Error()
			return Result{}
		}
		r.busy = true
		r.effect(EffSessionRename, "session_id", r.sessionID, "title", title)
		return Result{}
	}
	r.prompt.Key(k)
	return Result{}
}

// Update implements Updater: the Core's answer closes the dialog or shows why
// the rename failed.
func (r *Rename) Update(msg any) Result {
	v, ok := msg.(SessionOp)
	if !ok || v.Op != "rename" || v.SessionID != r.sessionID || !r.busy {
		return Result{}
	}
	r.busy = false
	if v.Err != "" {
		r.prompt.err = "Not renamed: " + v.Err
		return Result{}
	}
	return Result{Done: true, Accepted: true, Value: v.Title}
}

// Render implements Dialog.
func (r *Rename) Render(w, h int) []string {
	lines := r.prompt.Render(w, h)
	if r.busy && len(lines) > 1 {
		lines[len(lines)-1] = fit("saving…", w)
	}
	return lines
}
