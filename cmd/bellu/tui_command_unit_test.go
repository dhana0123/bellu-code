package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Requirement 1.2: an explicit --url that is reachable is used as given and
// never starts the embedded Core.
func TestTUIURLReachableIsUsedWithoutLauncher(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, "", "", true)
	if code, _, errOut := runTUI("--url", srv.URL); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.launcher.started != 0 || h.launch == nil || h.launch.Base != srv.URL {
		t.Fatalf("started=%d launch=%+v", h.launcher.started, h.launch)
	}
}

// Requirement 1.9: a Core that never answers fails after the connect deadline
// (the harness injects a 400ms deadline through tui.timeout) and the embedded
// Core is stopped.
func TestTUIConnectTimeoutWithSlowCore(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	h := newTUIHarness(t, "", "", true)
	h.launcher.addr = strings.TrimPrefix(slow.URL, "http://")
	start := time.Now()
	code, _, errOut := runTUI()
	if code != exitFailure || !strings.Contains(errOut, "cannot connect") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
	if h.launcher.started != 1 || h.launcher.stopped != 1 || h.launch != nil {
		t.Fatalf("started=%d stopped=%d launch=%v", h.launcher.started, h.launcher.stopped, h.launch)
	}
}

// Requirement 1.11: a 404 on --session against a reachable Core exits 1 with
// the session id and does not run the program.
func TestTUISessionNotFoundOnReachableCore(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	code, _, errOut := runTUI("--session", "missing")
	if code != exitFailure || !strings.Contains(errOut, `session "missing" was not found`) || h.launch != nil {
		t.Fatalf("code=%d stderr=%q launch=%v", code, errOut, h.launch)
	}
}

// Requirement 1.13: a 401 on the session lookup, and in the embedded case a
// 401 on info, report authentication failure and stop the embedded Core.
func TestTUIUnauthorizedStopsEmbeddedCore(t *testing.T) {
	srv := fakeCore(t, "right-secret")
	defer srv.Close()
	h := newTUIHarness(t, "", "wrong-secret", true)
	h.launcher.addr = strings.TrimPrefix(srv.URL, "http://")
	code, out, errOut := runTUI("--session", "known")
	if code != exitFailure || !strings.Contains(errOut, "authentication failed") || strings.Contains(out+errOut, "wrong-secret") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if h.launcher.stopped != 1 || h.launch != nil {
		t.Fatalf("stopped=%d launch=%v", h.launcher.stopped, h.launch)
	}
}

// Requirements 1.14: a known session id opens that session.
func TestTUIKnownSessionOpens(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	if code, _, errOut := runTUI("--session", "known"); code != exitOK || h.launch == nil || len(h.launch.Start) != 2 {
		t.Fatalf("code=%d stderr=%q launch=%+v", code, errOut, h.launch)
	}
}

// The real embedded Core launcher starts on a loopback port, answers
// /api/info, and refuses connections after stop.
func TestEmbeddedCoreLauncherStartsAndStops(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the real embedded Core")
	}
	isolate(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addr, stop, err := embeddedCore{}.Start(ctx)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	stopped := false
	defer func() {
		if !stopped {
			stop()
		}
	}()
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("addr=%q err=%v", addr, err)
	}
	resp, err := http.Get("http://" + addr + "/api/info")
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	stop()
	stopped = true
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = c.Close()
		t.Fatal("port still accepting after stop")
	}
}
