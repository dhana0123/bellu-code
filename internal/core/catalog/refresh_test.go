package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const remoteBody = `{"providers":{"r":{"name":"R","models":{"m":{"name":"Remote","release_date":"2025-01-02",` +
	`"limit":{"context":100,"input":80,"output":10},"cost":{"input":1,"output":2,"cache_read":0.1,"cache_write":1.5},` +
	`"capabilities":{"tools":true,"reasoning":true,"input":["text","image"],"output":["text"]}}}}}}`

// bodyServer serves whatever body/status are set at the time of the request.
type bodyServer struct {
	mu     sync.Mutex
	body   string
	status int
	hits   atomic.Int32
}

func (b *bodyServer) set(status int, body string) {
	b.mu.Lock()
	b.status, b.body = status, body
	b.mu.Unlock()
}

func (b *bodyServer) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	b.hits.Add(1)
	b.mu.Lock()
	status, body := b.status, b.body
	b.mu.Unlock()
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestIntervalAndTimeout(t *testing.T) {
	if RefreshInterval != 5*time.Minute || FetchTimeout != 10*time.Second {
		t.Fatalf("interval %s timeout %s", RefreshInterval, FetchTimeout)
	}
}

func TestStartsFromBundled(t *testing.T) {
	c, _ := newTest(t, "http://127.0.0.1:1")
	b, _ := Bundled()
	if c.Remote() || len(c.Snapshot()) != len(b) {
		t.Fatal("a new catalog must serve the bundled snapshot")
	}
}

func TestRefreshKeepsAllFields(t *testing.T) {
	srv := &bodyServer{status: 200, body: remoteBody}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c, _ := newTest(t, hs.URL)
	if err := c.Refresh(context.Background()); err != nil || !c.Remote() {
		t.Fatalf("refresh: %v", err)
	}
	m := c.Snapshot()["r"].Models["m"]
	want := Model{
		ProviderID: "r", ID: "m", Name: "Remote", ReleaseDate: "2025-01-02",
		Limit: Limit{Context: 100, Input: 80, Output: 10},
		Cost:  Cost{Input: 1, Output: 2, CacheRead: 0.1, CacheWrite: 1.5},
	}
	if m.Name != want.Name || m.ReleaseDate != want.ReleaseDate || m.Limit != want.Limit || !reflect.DeepEqual(m.Cost, want.Cost) ||
		!m.Capabilities.Tools || !m.Capabilities.Reasoning || !m.Capabilities.Attachment ||
		strings.Join(m.Capabilities.Input, ",") != "text,image" {
		t.Fatalf("fields lost: %+v", m)
	}
	if _, ok := c.Snapshot()["anthropic"]; ok {
		t.Fatal("the remote catalog replaces the bundled one")
	}
}

func TestFailedRefreshKeepsLastGood(t *testing.T) {
	srv := &bodyServer{status: 200, body: remoteBody}
	hs := httptest.NewServer(srv)
	c, buf := newTest(t, hs.URL)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	failures := []struct {
		status int
		body   string
		cause  string
	}{
		{200, "not json", "cannot be parsed"},
		{200, `{"providers":{}}`, "no usable models"},
		{200, `{"providers":{"r":{"models":{"m":{"limit":{"context":-1}}}}}}`, "no usable models"},
		{500, remoteBody, "HTTP 500"},
	}
	for _, f := range failures {
		srv.set(f.status, f.body)
		if err := c.Refresh(context.Background()); err == nil {
			t.Fatalf("%q should fail", f.body)
		}
		if _, ok := c.Snapshot()["r"]; !ok || !c.Remote() {
			t.Fatalf("%s: last good catalog was dropped", f.cause)
		}
		if !strings.Contains(buf.String(), f.cause) || !strings.Contains(buf.String(), "keeping the current catalog") {
			t.Fatalf("warning missing %q: %q", f.cause, buf.String())
		}
	}
	hs.Close()
	if err := c.Refresh(context.Background()); err == nil || !strings.Contains(buf.String(), "fetch failed") {
		t.Fatalf("closed server: %v %q", err, buf.String())
	}
	if _, ok := c.Snapshot()["r"]; !ok {
		t.Fatal("last good catalog was dropped after a network failure")
	}
}

func TestWarningOncePerCause(t *testing.T) {
	srv := &bodyServer{status: 502}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c, buf := newTest(t, hs.URL)
	for i := 0; i < 3; i++ {
		_ = c.Refresh(context.Background())
	}
	if n := strings.Count(buf.String(), "HTTP 502"); n != 1 {
		t.Fatalf("want one warning, got %d: %q", n, buf.String())
	}
	if _, ok := c.Snapshot()["anthropic"]; !ok {
		t.Fatal("bundled snapshot should stay when no fetch has succeeded")
	}
}

func TestRefreshCauses(t *testing.T) {
	for url, want := range map[string]string{
		"ftp://x/y":          "absolute http or https",
		"http://127.0.0.1:1": "fetch failed",
	} {
		c, buf := newTest(t, url)
		if err := c.Refresh(context.Background()); err == nil || !strings.Contains(buf.String(), want) {
			t.Errorf("url %q: err=%v log=%q", url, err, buf.String())
		}
	}
}

func TestUnsetSourceRestoresBundledQuietly(t *testing.T) {
	srv := &bodyServer{status: 200, body: remoteBody}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c, buf := newTest(t, hs.URL)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.SetURL("")
	if err := c.Refresh(context.Background()); !errors.Is(err, ErrNoSource) {
		t.Fatalf("want ErrNoSource, got %v", err)
	}
	if _, ok := c.Snapshot()["anthropic"]; !ok || c.Remote() {
		t.Fatal("unset source should restore the bundled snapshot")
	}
	if buf.Len() != 0 {
		t.Fatalf("unset source should not warn: %q", buf.String())
	}
}

func TestRefreshKeepsLiveLists(t *testing.T) {
	srv := &bodyServer{status: 200, body: remoteBody}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c, _ := newTest(t, hs.URL)
	c.SetLive("ollama", "Ollama", []Model{{ID: "llama3"}})
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	var live, remote bool
	for _, m := range c.Models(nil) {
		live = live || (m.ProviderID == "ollama" && m.ID == "llama3")
		remote = remote || (m.ProviderID == "r" && m.ID == "m")
	}
	if !live || !remote {
		t.Fatalf("live=%v remote=%v", live, remote)
	}
}

func TestFetchTimesOut(t *testing.T) {
	block := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer hs.Close()
	defer close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Fetch(ctx, nil, hs.URL); err == nil {
		t.Fatal("a stalled server must fail the fetch")
	}
}

func TestRunRefreshesPeriodicallyAndOnSourceChange(t *testing.T) {
	bad := &bodyServer{status: 502}
	good := &bodyServer{status: 200, body: remoteBody}
	hsBad, hsGood := httptest.NewServer(bad), httptest.NewServer(good)
	defer hsBad.Close()
	defer hsGood.Close()
	c, _ := newTest(t, hsBad.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.runEvery(ctx, 10*time.Millisecond); close(done) }()
	waitFor(t, func() bool { return bad.hits.Load() >= 3 })

	// A long interval: only the source change can trigger the next fetch.
	cancel()
	<-done
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	done = make(chan struct{})
	go func() { c.runEvery(ctx, time.Hour); close(done) }()
	waitFor(t, func() bool { return bad.hits.Load() >= 4 })
	c.SetURL(hsGood.URL)
	waitFor(t, func() bool { return c.Remote() })
	cancel()
	<-done
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
