package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// lidFrame is one generated stream frame; id is empty when the frame has none.
type lidFrame struct {
	id        string
	heartbeat bool
}

// lidDoer serves one scripted body per connection and records the
// Last-Event-ID header (and whether it was present) of every request.
type lidDoer struct {
	bodies  []string
	headers []string
	present []bool
}

func (d *lidDoer) Do(req *http.Request) (*http.Response, error) {
	v, ok := req.Header["Last-Event-Id"]
	d.present = append(d.present, ok)
	if ok {
		d.headers = append(d.headers, v[0])
	} else {
		d.headers = append(d.headers, "")
	}
	body := d.bodies[len(d.headers)-1]
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func lidBody(frames []lidFrame) string {
	var b strings.Builder
	for _, f := range frames {
		if f.id != "" {
			b.WriteString("id: " + f.id + "\n")
		}
		if f.heartbeat {
			b.WriteString("event: server.heartbeat\ndata: {}\n\n")
		} else {
			b.WriteString("event: session.updated\ndata: {}\n\n")
		}
	}
	return b.String()
}

// Feature: bellu-code-tui, Property 41: Reconnect carries the last received event id
//
// **Validates: Requirements 13.5**
func TestProp41ReconnectLastEventID(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		frameGen := rapid.Custom(func(t *rapid.T) lidFrame {
			f := lidFrame{heartbeat: rapid.Bool().Draw(t, "heartbeat")}
			if rapid.Bool().Draw(t, "hasID") {
				f.id = rapid.StringMatching(`[a-z0-9]{1,8}`).Draw(t, "id")
			}
			return f
		})
		conns := rapid.SliceOfN(rapid.SliceOfN(frameGen, 0, 6), 1, 6).Draw(rt, "conns")

		d := &lidDoer{}
		for _, c := range conns {
			d.bodies = append(d.bodies, lidBody(c))
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sleeps := 0
		s := &EventStream{BaseURL: "http://x", Doer: d, Sleep: func(_ context.Context, _ time.Duration) error {
			sleeps++
			if sleeps == len(conns) {
				cancel()
				return context.Canceled
			}
			return nil
		}}
		out := make(chan any, 64)
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-out:
				case <-done:
					return
				}
			}
		}()
		_ = s.Run(ctx, out)
		close(done)

		if len(d.headers) != len(conns) {
			rt.Fatalf("requests=%d want %d", len(d.headers), len(conns))
		}
		last := ""
		for i, c := range conns {
			if d.present[i] != (last != "") || d.headers[i] != last {
				rt.Fatalf("request %d: Last-Event-ID present=%v %q, want %q", i, d.present[i], d.headers[i], last)
			}
			for _, f := range c {
				if f.id != "" {
					last = f.id
				}
			}
		}
	})
}
