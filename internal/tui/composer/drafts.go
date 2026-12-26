package composer

import "time"

// DraftDelay is the trailing debounce before a draft is saved.
const DraftDelay = time.Second

// DraftStore is the part of statefiles.Store the drafts use.
type DraftStore interface {
	Draft(sessionID string) string
	SetDraft(sessionID, text string)
}

// Drafts saves the unsent text of one session after DraftDelay without edits.
// The caller invokes Tick on a timer (at most DraftDelay/2 apart keeps the
// save within 1 s of the last edit plus the tick period).
type Drafts struct {
	store   DraftStore
	clock   NowClock
	session string
	text    string
	last    time.Time
	dirty   bool
}

// NewDrafts creates the draft saver of a session.
func NewDrafts(store DraftStore, clock NowClock, sessionID string) *Drafts {
	return &Drafts{store: store, clock: clock, session: sessionID}
}

// Restore returns the saved draft of the session.
func (d *Drafts) Restore() string { return d.store.Draft(d.session) }

// Edit notes the current input and restarts the debounce.
func (d *Drafts) Edit(text string) {
	d.text = text
	d.last = d.clock.Now()
	d.dirty = true
}

// Tick saves the pending draft when DraftDelay has passed since the last edit.
// It reports whether a save happened.
func (d *Drafts) Tick() bool {
	if !d.dirty || d.clock.Now().Sub(d.last) < DraftDelay {
		return false
	}
	d.Flush()
	return true
}

// Flush saves a pending draft now, for example when the session closes.
func (d *Drafts) Flush() {
	if !d.dirty {
		return
	}
	d.store.SetDraft(d.session, d.text)
	d.dirty = false
}

// Clear drops the draft after a successful submit.
func (d *Drafts) Clear() {
	d.dirty = false
	d.text = ""
	d.store.SetDraft(d.session, "")
}

// NowClock supplies the current time.
type NowClock interface{ Now() time.Time }
