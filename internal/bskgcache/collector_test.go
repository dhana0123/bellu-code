package bskgcache

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
)

const testKey = "bskg-test-key-0123456789"

func openEngine(t *testing.T) graph.Engine {
	t.Helper()
	e, err := graph.Open(context.Background(), graph.Config{
		Enabled: true, Dir: filepath.Join(t.TempDir(), "g"),
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close(context.Background()) })
	return e
}

func seedPackage(t *testing.T, e graph.Engine, purl string) {
	t.Helper()
	_, err := e.Ingest().Apply(context.Background(), batch.Batch{
		Collector: "test/packages",
		Entities: []batch.Entity{{
			Type:       "package",
			Identity:   map[string]string{"connection": "local", "scope": "repo1", "purl": purl},
			Attributes: map[string]any{"name": purl},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

type fake struct {
	calls  atomic.Int32
	status atomic.Int32
	auth   atomic.Value
	paths  atomic.Value
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	f.auth.Store(r.Header.Get("Authorization"))
	f.paths.Store(r.URL.EscapedPath())
	if s := int(f.status.Load()); s != 0 && s != 200 {
		http.Error(w, "boom "+testKey, s)
		return
	}
	fmt.Fprint(w, `{"graph":{"version":"1"},"vulnerabilities":[`+
		`{"cveID":"CVE-2021-23337","severity":"HIGH","description":"template injection"},`+
		`{"id":"GHSA-xxxx-yyyy-zzzz","severity":"low","summary":"advisory"}]}`)
}

func newCollector(t *testing.T, srv *httptest.Server, key Key, logs *bytes.Buffer, now func() time.Time) (*Collector, graph.Engine) {
	t.Helper()
	e := openEngine(t)
	c := New(Options{
		Engine: e, Logger: slog.New(slog.NewTextHandler(logs, nil)), Now: now,
		Config: Config{URL: srv.URL, Key: key, RequestsPerMinute: 600, BackoffInitial: time.Minute, BackoffMax: 4 * time.Minute},
	})
	return c, e
}

func count(t *testing.T, e graph.Engine, kind string) int {
	t.Helper()
	pg, err := e.Query().Find(context.Background(), graph.FindQuery{Type: kind})
	if err != nil {
		t.Fatal(err)
	}
	return len(pg.Items)
}

func TestCollectorWritesCacheAndReusesIt(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	var logs bytes.Buffer
	c, e := newCollector(t, srv, testKey, &logs, nil)
	seedPackage(t, e, "pkg:npm/lodash@4.17.20")
	seedPackage(t, e, "pkg:npm/lodash@4.17.21") // same versionless purl: one request

	c.RunOnce(context.Background())
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
	if got := f.auth.Load(); got != "Bearer "+testKey {
		t.Fatalf("Authorization header not sent as Bearer")
	}
	if p := f.paths.Load().(string); strings.Contains(p, "4.17") {
		t.Fatalf("version leaked into request path: %s", p)
	}
	if count(t, e, "bskg_lookup") != 1 || count(t, e, "cve") != 1 || count(t, e, "advisory") != 1 {
		t.Fatalf("unexpected cache entities")
	}
	c.RunOnce(context.Background())
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("fresh cache sent a request: calls = %d", n)
	}
	if s := c.Status(); !s.Configured || s.Fresh != 1 || s.LastSuccessAt == nil {
		t.Fatalf("status = %+v", s)
	}
}

func TestCollectorReQueriesAfterTTL(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	clock := time.Now()
	var logs bytes.Buffer
	c, e := newCollector(t, srv, testKey, &logs, func() time.Time { return clock })
	seedPackage(t, e, "pkg:npm/lodash@4.17.20")
	c.RunOnce(context.Background())
	clock = clock.Add(25 * time.Hour)
	c.RunOnce(context.Background())
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
}

func TestCollectorFailureKeepsCacheBacksOffAndNeverLogsKey(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	clock := time.Now()
	var logs bytes.Buffer
	c, e := newCollector(t, srv, testKey, &logs, func() time.Time { return clock })
	seedPackage(t, e, "pkg:npm/lodash@4.17.20")
	c.RunOnce(context.Background())

	f.status.Store(500)
	clock = clock.Add(25 * time.Hour)
	c.RunOnce(context.Background())
	if count(t, e, "cve") != 1 {
		t.Fatal("failure removed cached data")
	}
	s := c.Status()
	if s.Stale != 1 || s.LastError == "" {
		t.Fatalf("status = %+v", s)
	}
	calls := f.calls.Load()
	c.RunOnce(context.Background()) // inside the backoff window
	if f.calls.Load() != calls {
		t.Fatal("retried before backoff elapsed")
	}
	clock = clock.Add(2 * time.Minute)
	c.RunOnce(context.Background())
	if f.calls.Load() != calls+1 {
		t.Fatal("did not retry after backoff")
	}
	if strings.Contains(logs.String(), testKey) || strings.Contains(fmt.Sprintf("%v %+v %#v", c.cfg, c.cfg, c.cfg), testKey) || strings.Contains(fmt.Sprint(s), testKey) {
		t.Fatal("key leaked")
	}
}

func TestCollectorUnconfiguredSendsNothingAndLogsOnce(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	var logs bytes.Buffer
	c, e := newCollector(t, srv, "", &logs, nil)
	seedPackage(t, e, "pkg:npm/lodash@4.17.20")
	c.RunOnce(context.Background())
	seedPackage(t, e, "pkg:npm/express@4.0.0")
	c.RunOnce(context.Background())
	if f.calls.Load() != 0 {
		t.Fatal("request sent without a key")
	}
	if n := strings.Count(logs.String(), "bskg.api_key"); n != 1 {
		t.Fatalf("log lines naming bskg.api_key = %d, want 1", n)
	}
	if c.Status().Configured {
		t.Fatal("status says configured")
	}
}

func TestBackoff(t *testing.T) {
	cases := []struct {
		n    int
		want time.Duration
	}{{1, time.Minute}, {2, 2 * time.Minute}, {3, 4 * time.Minute}, {4, 4 * time.Minute}, {60, 4 * time.Minute}}
	for _, tc := range cases {
		if got := backoff(time.Minute, 4*time.Minute, tc.n); got != tc.want {
			t.Errorf("backoff(%d) = %s, want %s", tc.n, got, tc.want)
		}
	}
}

func TestKeyNeverPrints(t *testing.T) {
	k := Key(testKey)
	for _, s := range []string{fmt.Sprint(k), fmt.Sprintf("%v %+v %#v %s %q", k, k, k, k, k)} {
		if strings.Contains(s, testKey) {
			t.Fatalf("key printed: %s", s)
		}
	}
}

func TestQueueDedupAndBatchSize(t *testing.T) {
	q := newQueue()
	q.add("pkg:npm/b", "1")
	q.add("pkg:npm/a", "2")
	if q.add("pkg:npm/a", "3") {
		t.Fatal("duplicate purl queued twice")
	}
	got := q.take(1)
	if len(got) != 1 || got[0].purl != "pkg:npm/a" || len(got[0].ids()) != 2 || q.len() != 1 {
		t.Fatalf("take = %+v", got)
	}
}

func TestRunPicksUpNewPackageFromChangeFeed(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	var logs bytes.Buffer
	c, e := newCollector(t, srv, testKey, &logs, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	time.Sleep(200 * time.Millisecond)
	seedPackage(t, e, "pkg:npm/lodash@4.17.20")
	deadline := time.Now().Add(5 * time.Second)
	for f.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if f.calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", f.calls.Load())
	}
}
