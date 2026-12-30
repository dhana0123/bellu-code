package statefiles

import (
	"strings"
	"time"
)

// StashLimit is the number of Stash entries kept.
const StashLimit = 50

const fileStash = "stash.json"

// StashAttachment is an attachment reference saved with a stashed draft.
type StashAttachment struct {
	Label string `json:"label"`
	Ref   string `json:"ref"`
	Mime  string `json:"mime,omitempty"`
}

// StashEntry is one saved Composer draft.
type StashEntry struct {
	Text        string            `json:"text"`
	Attachments []StashAttachment `json:"attachments,omitempty"`
	At          time.Time         `json:"at"`
}

// FirstLine returns the first line of the entry text.
func (e StashEntry) FirstLine() string {
	line, _, _ := strings.Cut(e.Text, "\n")
	return line
}

func cloneEntry(e StashEntry) StashEntry {
	e.Attachments = append([]StashAttachment(nil), e.Attachments...)
	return e
}

// StashPush saves e at the top of the Stash. The oldest entry is dropped when
// the Stash would exceed StashLimit. An entry with no text and no attachments
// is ignored. A zero At is set to the current time. It reports whether the
// entry was saved.
func (s *Store) StashPush(e StashEntry) bool {
	if e.Text == "" && len(e.Attachments) == 0 {
		return false
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.UTC().Round(0) // drop the monotonic reading so a reload compares equal
	s.mu.Lock()
	defer s.mu.Unlock()
	st := append([]StashEntry{cloneEntry(e)}, s.stash...)
	if len(st) > StashLimit {
		st = st[:StashLimit]
	}
	s.stash = st
	s.save(fileStash, s.stash)
	return true
}

// StashList returns a copy of the entries, newest first.
func (s *Store) StashList() []StashEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]StashEntry, len(s.stash))
	for i, e := range s.stash {
		out[i] = cloneEntry(e)
	}
	return out
}

// StashTake removes the entry at index i (0 is the newest) and returns it.
func (s *Store) StashTake(i int) (StashEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i < 0 || i >= len(s.stash) {
		return StashEntry{}, false
	}
	e := s.stash[i]
	s.stash = append(append([]StashEntry(nil), s.stash[:i]...), s.stash[i+1:]...)
	s.save(fileStash, s.stash)
	return e, true
}

// StashPop removes and returns the newest entry.
func (s *Store) StashPop() (StashEntry, bool) { return s.StashTake(0) }

// StashDelete removes the entry at index i, keeping the order of the others.
func (s *Store) StashDelete(i int) bool {
	_, ok := s.StashTake(i)
	return ok
}
