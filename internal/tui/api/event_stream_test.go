package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func TestNextDelay(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for i, w := range want {
		if got := NextDelay(i); got != w*time.Second {
			t.Fatalf("NextDelay(%d)=%v", i, got)
		}
	}
	if NextDelay(1000) != 30*time.Second {
		t.Fatal("cap")
	}
}

func TestNextDelayProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 200).Draw(t, "n")
		d := NextDelay(n)
		if d < time.Second || d > 30*time.Second || NextDelay(n+1) < d {
			t.Fatalf("bad delay %v at %d", d, n)
		}
	})
}

func TestStreamParser(t *testing.T) {
	in := ": hi\n\nretry: 500\nid: 7\nevent: text.delta\ndata: a\ndata: b\n\nevent: nope\r\ndata: {}\r\n\n"
	p := newStreamParser(strings.NewReader(in))
	f, err := p.next()
	if err != nil || f.id != "7" || !f.hasID || f.typ != "text.delta" || f.data != "a\nb" || f.retry != 500 {
		t.Fatalf("%+v %v", f, err)
	}
	f, err = p.next()
	if err != nil || f.typ != "nope" || f.data != "{}" || f.hasID {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err = p.next(); err != io.EOF {
		t.Fatal(err)
	}
}

type fakeDoer struct {
	mu      sync.Mutex
	bodies  []string
	headers []string
	n       int
}

func (d *fakeDoer) Do(r *http.Request) (*http.Response, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.headers = append(d.headers, r.Header.Get("Last-Event-ID"))
	i := d.n
	d.n++
	if i >= len(d.bodies) {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(d.bodies[i]))}, nil
}

func TestEventStreamReconnectAndLastID(t *testing.T) {
	d := &fakeDoer{bodies: []string{
		"id: 1\nevent: session.idle\ndata: {}\n\nevent: server.heartbeat\ndata: {}\n\n",
		"event: weird\ndata: x\n\n",
	}}
	var delays []time.Duration
	ctx, cancel := context.WithCancel(context.Background())
	s := &EventStream{BaseURL: "http://x", Doer: d, Sleep: func(_ context.Context, dl time.Duration) error {
		delays = append(delays, dl)
		if len(delays) == 4 {
			cancel()
			return context.Canceled
		}
		return nil
	}}
	out := make(chan any, 64)
	_ = s.Run(ctx, out)
	close(out)
	var kinds []string
	for m := range out {
		switch v := m.(type) {
		case StreamConnMsg:
			kinds = append(kinds, map[StreamConnState]string{StreamConnected: "C", StreamReconnecting: "R"}[v.State])
		case EventMsg:
			kinds = append(kinds, "E:"+v.Type)
		case UnknownEvent:
			kinds = append(kinds, "U:"+v.Type)
		}
	}
	if got := strings.Join(kinds, ","); got != "C,E:session.idle,E:server.heartbeat,R,C,U:weird,R" {
		t.Fatal(got)
	}
	// Reconnect after a successful connection starts at 1 s again; failures then double.
	want := []time.Duration{time.Second, time.Second, 2 * time.Second, 4 * time.Second}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delays %v", delays)
		}
	}
	if d.headers[0] != "" || d.headers[1] != "1" || d.headers[2] != "1" {
		t.Fatalf("headers %q", d.headers)
	}
}

type blockDoer struct{ pr *io.PipeReader }

func (d blockDoer) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: d.pr}, nil
}

func TestEventStreamSilenceReconnects(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &EventStream{BaseURL: "http://x", Doer: blockDoer{pr}, Silence: 30 * time.Millisecond,
		Sleep: func(context.Context, time.Duration) error { cancel(); return context.Canceled }}
	out := make(chan any, 8)
	_ = s.Run(ctx, out)
	if m := <-out; m != (StreamConnMsg{State: StreamConnected}) {
		t.Fatal(m)
	}
	if m := <-out; m != (StreamConnMsg{State: StreamReconnecting}) {
		t.Fatal(m)
	}
}
