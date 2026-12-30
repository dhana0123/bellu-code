package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// Reconnect and liveness timings for the event stream (Requirement 13.3).
const (
	EventBackoffInitial = time.Second
	EventBackoffMax     = 30 * time.Second
	// EventSilenceTimeout is twice the Core heartbeat interval.
	EventSilenceTimeout = 2 * event.HeartbeatInterval
	eventPath           = "/api/event"
)

// NextDelay returns the wait before reconnect attempt number failures+1:
// 1 s for zero failures, doubling per failure, capped at 30 s.
func NextDelay(failures int) time.Duration {
	if failures < 0 {
		failures = 0
	}
	d := EventBackoffInitial
	for i := 0; i < failures; i++ {
		d *= 2
		if d >= EventBackoffMax {
			return EventBackoffMax
		}
	}
	return d
}

// StreamConnState is the event stream connection state shown in the status strip.
type StreamConnState int

const (
	StreamReconnecting StreamConnState = iota
	StreamConnected
)

// StreamConnMsg reports a connection state change.
type StreamConnMsg struct{ State StreamConnState }

// EventMsg is one event received from the Core.
type EventMsg struct {
	ID   string
	Type string
	Data json.RawMessage
}

// UnknownEvent is a frame whose type is missing or not a known Core event type.
type UnknownEvent struct {
	ID   string
	Type string
	Data json.RawMessage
}

// StreamDoer performs HTTP requests (satisfied by *http.Client).
type StreamDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// EventStream reads the Core's server-sent event stream and reconnects on failure.
type EventStream struct {
	BaseURL string
	Doer    StreamDoer
	// Auth, when set, adds credentials to each request.
	Auth func(*http.Request)
	// Silence overrides EventSilenceTimeout when positive.
	Silence time.Duration
	// Sleep overrides the reconnect wait when set (for tests).
	Sleep func(ctx context.Context, d time.Duration) error

	lastID string
}

// LastEventID returns the id of the last event received that carried an id line.
func (s *EventStream) LastEventID() string { return s.lastID }

var knownEventTypes = func() map[string]bool {
	m := make(map[string]bool, len(event.AllTypes))
	for _, t := range event.AllTypes {
		m[t] = true
	}
	return m
}()

type streamFrame struct {
	id, typ string
	hasID   bool
	data    string
	retry   int
}

// streamParser parses the text/event-stream format.
type streamParser struct{ r *bufio.Reader }

func newStreamParser(r io.Reader) *streamParser { return &streamParser{r: bufio.NewReader(r)} }

// next returns the next frame carrying an event type or data. Comment-only
// and empty blocks are skipped.
func (p *streamParser) next() (streamFrame, error) {
	var f streamFrame
	var data []string
	var any bool
	for {
		line, err := p.r.ReadString('\n')
		if err != nil && line == "" {
			return streamFrame{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "":
			if any {
				f.data = strings.Join(data, "\n")
				return f, nil
			}
		case line[0] == ':':
			// comment
		default:
			name, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch name {
			case "id":
				f.id, f.hasID = value, true
				any = true
			case "event":
				f.typ = value
				any = true
			case "data":
				data = append(data, value)
				any = true
			case "retry":
				if n, e := strconv.Atoi(value); e == nil && n >= 0 {
					f.retry = n
				}
			}
		}
		if err != nil {
			return streamFrame{}, err
		}
	}
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run connects, delivers messages to out and reconnects until ctx is done.
func (s *EventStream) Run(ctx context.Context, out chan<- any) error {
	sleep := s.Sleep
	if sleep == nil {
		sleep = defaultSleep
	}
	failures := 0
	state := StreamConnState(-1)
	emit := func(m any) bool {
		select {
		case out <- m:
			return true
		case <-ctx.Done():
			return false
		}
	}
	setState := func(st StreamConnState) bool {
		if st == state {
			return true
		}
		state = st
		return emit(StreamConnMsg{State: st})
	}
	for ctx.Err() == nil {
		err := s.connect(ctx, emit, func() bool {
			failures = 0
			return setState(StreamConnected)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = err
		if !setState(StreamReconnecting) {
			return ctx.Err()
		}
		d := NextDelay(failures)
		failures++
		if e := sleep(ctx, d); e != nil {
			return e
		}
	}
	return ctx.Err()
}

func (s *EventStream) connect(ctx context.Context, emit func(any) bool, onOpen func() bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.BaseURL, "/")+eventPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if s.lastID != "" {
		req.Header.Set("Last-Event-ID", s.lastID)
	}
	if s.Auth != nil {
		s.Auth(req)
	}
	resp, err := s.Doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("event stream: status %d", resp.StatusCode)
	}
	if !onOpen() {
		return ctx.Err()
	}

	type result struct {
		f   streamFrame
		err error
	}
	frames := make(chan result)
	go func() {
		p := newStreamParser(resp.Body)
		for {
			f, e := p.next()
			select {
			case frames <- result{f, e}:
			case <-ctx.Done():
				return
			}
			if e != nil {
				return
			}
		}
	}()

	silence := s.Silence
	if silence <= 0 {
		silence = EventSilenceTimeout
	}
	timer := time.NewTimer(silence)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("event stream: silent too long")
		case r := <-frames:
			if r.err != nil {
				return r.err
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(silence)
			if r.f.hasID {
				s.lastID = r.f.id
			}
			data := json.RawMessage(r.f.data)
			var m any = EventMsg{ID: r.f.id, Type: r.f.typ, Data: data}
			if !knownEventTypes[r.f.typ] {
				m = UnknownEvent{ID: r.f.id, Type: r.f.typ, Data: data}
			}
			if !emit(m) {
				return ctx.Err()
			}
		}
	}
}
