package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// scriptedDoer succeeds or fails each connect attempt according to a script.
type scriptedDoer struct {
	script []bool // true = successful connection
	n      int
}

func (d *scriptedDoer) Do(*http.Request) (*http.Response, error) {
	ok := d.script[d.n]
	d.n++
	if !ok {
		return nil, errors.New("connect refused")
	}
	body := "event: server.heartbeat\ndata: {}\n\n"
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// Feature: bellu-code-tui, Property 40: Reconnect backoff doubles to a 30-second cap and resets
//
// **Validates: Requirements 13.3, 13.4**
func TestProp40ReconnectBackoff(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		script := rapid.SliceOfN(rapid.Bool(), 1, 80).Draw(rt, "script")
		d := &scriptedDoer{script: script}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var delays []time.Duration
		s := &EventStream{BaseURL: "http://x", Doer: d, Sleep: func(_ context.Context, dl time.Duration) error {
			delays = append(delays, dl)
			if len(delays) == len(script) {
				cancel()
				return context.Canceled
			}
			return nil
		}}
		out := make(chan any, 4*len(script)+8)
		_ = s.Run(ctx, out)

		// Unlimited attempts: every scripted attempt was made, none dropped.
		if d.n != len(script) || len(delays) != len(script) {
			rt.Fatalf("attempts=%d delays=%d want %d", d.n, len(delays), len(script))
		}
		// Model: delay is 1 s after a success, otherwise doubles per consecutive
		// failed attempt since, capped at 30 s.
		prior := 0
		for i, ok := range script {
			if ok {
				prior = 0
			}
			want := time.Second
			for j := 0; j < prior && want < 30*time.Second; j++ {
				want *= 2
			}
			if want > 30*time.Second {
				want = 30 * time.Second
			}
			if delays[i] != want {
				rt.Fatalf("attempt %d (script %v): delay %v want %v", i, script, delays[i], want)
			}
			if ok && delays[i] != time.Second {
				rt.Fatalf("attempt %d: delay after success %v, want 1s", i, delays[i])
			}
			prior++
		}
	})
}
