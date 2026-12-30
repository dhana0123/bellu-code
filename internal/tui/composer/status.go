package composer

import (
	"context"
	"time"
)

// StatusInterval is how often the status is refreshed; it keeps a Core change
// visible within 1 s.
const StatusInterval = 500 * time.Millisecond

// Status is what the composer status line shows.
type Status struct {
	Agent        string
	Model        string
	Effort       string
	ContextUsed  int
	ContextLimit int
}

// StatusFetcher reads the composer status from the Core.
type StatusFetcher func(ctx context.Context, sessionID string) (Status, error)

// StatusLine keeps the latest status. A failed fetch keeps the old value.
type StatusLine struct {
	fetch   StatusFetcher
	clock   NowClock
	session string
	cur     Status
	last    time.Time
	fetched bool
	err     error
}

// NewStatusLine creates the status line of a session.
func NewStatusLine(fetch StatusFetcher, clock NowClock, sessionID string) *StatusLine {
	return &StatusLine{fetch: fetch, clock: clock, session: sessionID}
}

// Current returns the last known status and the last fetch error.
func (s *StatusLine) Current() (Status, error) { return s.cur, s.err }

// Due reports whether a refresh is needed.
func (s *StatusLine) Due() bool {
	return !s.fetched || s.clock.Now().Sub(s.last) >= StatusInterval
}

// Refresh fetches the status and reports whether it changed.
func (s *StatusLine) Refresh(ctx context.Context) bool {
	s.last = s.clock.Now()
	s.fetched = true
	st, err := s.fetch(ctx, s.session)
	s.err = err
	if err != nil || st == s.cur {
		return false
	}
	s.cur = st
	return true
}

// Poll refreshes only when due.
func (s *StatusLine) Poll(ctx context.Context) bool {
	if !s.Due() {
		return false
	}
	return s.Refresh(ctx)
}
