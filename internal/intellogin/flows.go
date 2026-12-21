package intellogin

import (
	"sync"
	"time"
)

const (
	// StateTTL is how long a pending browser login state is kept.
	StateTTL = 10 * time.Minute
	// MaxStates caps the number of pending browser login states.
	MaxStates = 8
	// DefaultInterval is the device poll interval used when Intel gives none.
	DefaultInterval = 5 * time.Second
	// SlowDownStep is added to the poll interval on each slow_down answer.
	SlowDownStep = 5 * time.Second
)

// PendingState is the data kept for one browser login between start and callback.
type PendingState struct {
	Verifier    string
	RedirectURI string
	Expires     time.Time
}

// DeviceFlow is the single pending device authorization. DeviceCode stays
// inside the server and is never sent to the browser.
type DeviceFlow struct {
	DeviceCode string
	Interval   time.Duration
	Expires    time.Time
	lastPoll   time.Time
	polled     bool
}

type stateEntry struct {
	PendingState
	state string
	seq   uint64
}

// Flows holds in-memory login state. It is safe for concurrent use.
type Flows struct {
	now    func() time.Time
	mu     sync.Mutex
	seq    uint64
	states map[string]stateEntry
	device *DeviceFlow
}

// NewFlows returns empty Flows. A nil now uses time.Now.
func NewFlows(now func() time.Time) *Flows {
	if now == nil {
		now = time.Now
	}
	return &Flows{now: now, states: map[string]stateEntry{}}
}

func (f *Flows) sweep(t time.Time) {
	for k, e := range f.states {
		if !t.Before(e.Expires) {
			delete(f.states, k)
		}
	}
}

// PutState stores a state for 10 minutes. At the cap of 8 the oldest entry is evicted.
func (f *Flows) PutState(state, verifier, redirectURI string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.now()
	f.sweep(t)
	delete(f.states, state)
	for len(f.states) >= MaxStates {
		var oldest string
		var min uint64
		first := true
		for k, e := range f.states {
			if first || e.seq < min {
				oldest, min, first = k, e.seq, false
			}
		}
		delete(f.states, oldest)
	}
	f.seq++
	f.states[state] = stateEntry{
		PendingState: PendingState{Verifier: verifier, RedirectURI: redirectURI, Expires: t.Add(StateTTL)},
		state:        state,
		seq:          f.seq,
	}
}

// Take removes and returns the state. It succeeds at most once per state and
// fails for unknown or expired states.
func (f *Flows) Take(state string) (PendingState, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.states[state]
	if !ok {
		return PendingState{}, false
	}
	delete(f.states, state)
	if !f.now().Before(e.Expires) {
		return PendingState{}, false
	}
	return e.PendingState, true
}

// Len returns the number of unexpired pending states.
func (f *Flows) Len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep(f.now())
	return len(f.states)
}

// SetDevice records a new device flow, replacing any pending one.
func (f *Flows) SetDevice(a DeviceAuth) {
	iv := time.Duration(a.Interval) * time.Second
	if iv <= 0 {
		iv = DefaultInterval
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.device = &DeviceFlow{
		DeviceCode: a.DeviceCode,
		Interval:   iv,
		Expires:    f.now().Add(time.Duration(a.ExpiresIn) * time.Second),
	}
}

// Device returns a copy of the pending device flow, if any and unexpired.
func (f *Flows) Device() (DeviceFlow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.device == nil || !f.now().Before(f.device.Expires) {
		f.device = nil
		return DeviceFlow{}, false
	}
	return *f.device, true
}

// ClearDevice drops the pending device flow.
func (f *Flows) ClearDevice() {
	f.mu.Lock()
	f.device = nil
	f.mu.Unlock()
}

// TryPoll reports whether Intel may be contacted now. It returns true and
// records the poll time when at least one interval has passed since the last
// allowed poll. Otherwise it returns false and Intel must not be contacted.
func (f *Flows) TryPoll() (DeviceFlow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.now()
	if f.device == nil || !t.Before(f.device.Expires) {
		f.device = nil
		return DeviceFlow{}, false
	}
	d := f.device
	if d.polled && t.Sub(d.lastPoll) < d.Interval {
		return *d, false
	}
	d.polled, d.lastPoll = true, t
	return *d, true
}

// SlowDown adds 5 seconds to the pending device flow's interval.
func (f *Flows) SlowDown() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.device != nil {
		f.device.Interval += SlowDownStep
	}
}
