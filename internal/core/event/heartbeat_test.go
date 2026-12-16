package event

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock is a manually advanced Clock. Timers fire only from Advance.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeTimer
	created int
}

type fakeTimer struct {
	c        chan time.Time
	deadline time.Time
	done     bool
	clock    *fakeClock
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) NewTimer(d time.Duration) Timer {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &fakeTimer{c: make(chan time.Time, 1), deadline: f.now.Add(d), clock: f}
	f.timers = append(f.timers, t)
	f.created++
	return t
}

func (t *fakeTimer) C() <-chan time.Time { return t.c }

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

// Advance moves time forward and fires every live timer that is due.
func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	for _, t := range f.timers {
		if !t.done && !t.deadline.After(f.now) {
			t.done = true
			t.c <- f.now
		}
	}
}

func (f *fakeClock) timersCreated() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.created
}

// sseRecorder is a ResponseWriter that stamps each flush with fake time.
type sseRecorder struct {
	*httptest.ResponseRecorder
	mu    sync.Mutex
	clock *fakeClock
	seen  int // bytes already stamped
	msgs  []sseMsg
}

type sseMsg struct {
	text string
	at   time.Time
}

func (r *sseRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ResponseRecorder.Write(p)
}

func (r *sseRecorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	body := r.Body.String()[r.seen:]
	r.seen += len(body)
	for _, part := range strings.SplitAfter(body, "\n\n") {
		if part != "" {
			r.msgs = append(r.msgs, sseMsg{text: part, at: r.clock.Now()})
		}
	}
}

func (r *sseRecorder) messages() []sseMsg {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sseMsg(nil), r.msgs...)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func startStream(t *testing.T, bus *Bus, clock *fakeClock) (*sseRecorder, func()) {
	t.Helper()
	rec := &sseRecorder{ResponseRecorder: httptest.NewRecorder(), clock: clock}
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/event", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewSSEHandler(bus, clock).ServeHTTP(rec, req)
	}()
	waitFor(t, "server.connected and first timer", func() bool {
		return len(rec.messages()) >= 1 && clock.timersCreated() >= 1
	})
	return rec, func() {
		cancel()
		<-done
	}
}

func countHeartbeats(msgs []sseMsg) int {
	n := 0
	for _, m := range msgs {
		if strings.Contains(m.text, "event: "+TypeServerHeartbeat+"\n") {
			n++
		}
	}
	return n
}

// Requirement 11.2: a connection silent for 30 s gets exactly one heartbeat.
func TestHeartbeatAfter30sSilence(t *testing.T) {
	clock := newFakeClock()
	rec, stop := startStream(t, New(), clock)
	defer stop()

	clock.Advance(HeartbeatInterval - time.Nanosecond)
	time.Sleep(20 * time.Millisecond) // give a wrong early heartbeat a chance to appear
	if n := countHeartbeats(rec.messages()); n != 0 {
		t.Fatalf("heartbeat before 30 s: %d", n)
	}

	clock.Advance(time.Nanosecond)
	waitFor(t, "heartbeat", func() bool { return countHeartbeats(rec.messages()) == 1 })

	hb := rec.messages()[1]
	if strings.Contains(hb.text, "id:") {
		t.Fatalf("heartbeat must carry no id line: %q", hb.text)
	}
	if !strings.Contains(hb.text, `data: {"time":"2025-01-01T00:00:30Z"}`) {
		t.Fatalf("unexpected heartbeat payload: %q", hb.text)
	}

	// The next heartbeat needs another full 30 s of silence.
	waitFor(t, "second timer", func() bool { return clock.timersCreated() >= 2 })
	clock.Advance(HeartbeatInterval)
	waitFor(t, "second heartbeat", func() bool { return countHeartbeats(rec.messages()) == 2 })
}

// Requirement 11.2: a real event resets the silence window, and the gap
// between any two consecutive messages never exceeds 30 s.
func TestHeartbeatGapsNeverExceed30s(t *testing.T) {
	clock := newFakeClock()
	bus := New()
	rec, stop := startStream(t, bus, clock)
	defer stop()

	// Alternate real events and silences of varying length.
	steps := []time.Duration{10, 29, 30, 5, 30, 30, 1, 29}
	for _, s := range steps {
		before := len(rec.messages())
		created := clock.timersCreated()
		clock.Advance(s * time.Second)
		if s < 30 {
			bus.Publish(TypeSessionUpdated, nil)
			waitFor(t, "event written", func() bool { return len(rec.messages()) > before })
		} else {
			waitFor(t, "heartbeat written", func() bool { return len(rec.messages()) > before })
		}
		waitFor(t, "timer re-armed", func() bool { return clock.timersCreated() > created })
	}

	msgs := rec.messages()
	if countHeartbeats(msgs) == 0 {
		t.Fatal("expected at least one heartbeat")
	}
	for i := 1; i < len(msgs); i++ {
		if gap := msgs[i].at.Sub(msgs[i-1].at); gap > HeartbeatInterval {
			t.Fatalf("gap %v between messages %d and %d exceeds 30 s", gap, i-1, i)
		}
	}
}
