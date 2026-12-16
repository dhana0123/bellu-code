package bskgcache

import (
	"sync"
	"time"
)

// Lookup states of one package.
const (
	StateFresh  = "fresh"
	StateStale  = "stale"
	StateFailed = "failed"
)

// Status is the cache status that GET /api/experimental/cve/bskg/status
// reports. It holds no key, URL or response text.
type Status struct {
	Configured    bool       `json:"configured"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	Fresh         int        `json:"fresh"`
	Stale         int        `json:"stale"`
	Failed        int        `json:"failed"`
	LastError     string     `json:"last_error,omitempty"`
}

// entry is the in-memory lookup state of one purl.
type entry struct {
	fetchedAt time.Time // zero when there is no cached lookup
	failures  int
	nextTry   time.Time // zero when no retry is pending
	failed    bool      // the last attempt failed
}

// tracker holds lookup state for every purl the collector has seen.
type tracker struct {
	mu          sync.Mutex
	entries     map[string]*entry
	lastSuccess time.Time
	lastError   string
}

func newTracker() *tracker { return &tracker{entries: map[string]*entry{}} }

func (t *tracker) get(purl string) *entry {
	e, ok := t.entries[purl]
	if !ok {
		e = &entry{}
		t.entries[purl] = e
	}
	return e
}

// observe records a cached lookup read from the graph. It never lowers a newer
// fetch time that the collector wrote itself.
func (t *tracker) observe(purl string, fetchedAt time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(purl)
	if fetchedAt.After(e.fetchedAt) {
		e.fetchedAt = fetchedAt
	}
}

// due reports whether purl needs a lookup at now: it has no cached lookup, or
// the lookup is older than ttl, and no backoff is pending.
func (t *tracker) due(purl string, now time.Time, ttl time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[purl]
	if !ok {
		return true
	}
	if !e.nextTry.IsZero() && now.Before(e.nextTry) {
		return false
	}
	return e.fetchedAt.IsZero() || now.Sub(e.fetchedAt) >= ttl
}

func (t *tracker) success(purl string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(purl)
	e.fetchedAt, e.failures, e.nextTry, e.failed = at, 0, time.Time{}, false
	t.lastSuccess, t.lastError = at, ""
}

// failure records a failed attempt and returns the wait before the next one.
func (t *tracker) failure(purl string, now time.Time, initial, maxWait time.Duration, cause string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(purl)
	e.failed = true
	wait := backoff(initial, maxWait, e.failures+1)
	e.failures++
	e.nextTry = now.Add(wait)
	t.lastError = cause
	return wait
}

func (t *tracker) snapshot(now time.Time, ttl time.Duration, configured bool) Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Status{Configured: configured, LastError: t.lastError}
	if !t.lastSuccess.IsZero() {
		ls := t.lastSuccess
		s.LastSuccessAt = &ls
	}
	for _, e := range t.entries {
		switch {
		case e.failed && e.fetchedAt.IsZero():
			s.Failed++
		case e.failed || (!e.fetchedAt.IsZero() && now.Sub(e.fetchedAt) >= ttl):
			s.Stale++
		case !e.fetchedAt.IsZero():
			s.Fresh++
		}
	}
	return s
}
