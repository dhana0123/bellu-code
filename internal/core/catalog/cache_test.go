package catalog

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func newCached(t *testing.T, url, dir string) *Catalog {
	t.Helper()
	c, err := New(Options{URL: url, CacheDir: dir, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func etagServer(hits, conditional *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(remoteBody))
	}))
}

func TestCache200Then304AndRestart(t *testing.T) {
	var hits, cond atomic.Int32
	hs := etagServer(&hits, &cond)
	defer hs.Close()
	dir := t.TempDir()
	c := newCached(t, hs.URL, dir)
	if c.Remote() {
		t.Fatal("no cache yet: must start bundled")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := (diskCache{dir}).Load(hs.URL); !ok {
		t.Fatal("200 must write the cache")
	}
	if err := c.Refresh(context.Background()); err != nil || cond.Load() != 1 {
		t.Fatalf("second refresh: err %v conditional %d", err, cond.Load())
	}
	if _, ok := c.Snapshot()["r"]; !ok {
		t.Fatal("304 must keep the cached document")
	}
	// Restart: the cache loads before any network call.
	n := hits.Load()
	c2 := newCached(t, hs.URL, dir)
	if _, ok := c2.Snapshot()["r"]; !ok || !c2.Remote() || hits.Load() != n {
		t.Fatal("restart must load the cache without a request")
	}
	// Another URL must not see this cache.
	if c3 := newCached(t, hs.URL+"/other", dir); c3.Remote() {
		t.Fatal("cache of another URL was served")
	}
}

func TestCacheCorruptAndMissing(t *testing.T) {
	dir := t.TempDir()
	url := "http://example.invalid/x"
	if _, ok := (diskCache{dir}).Load(url); ok {
		t.Fatal("missing cache loaded")
	}
	if err := (diskCache{dir}).Store(cached{URL: url, Body: []byte(remoteBody), ETag: `"v1"`}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, cacheBodyFile), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newCached(t, url, dir)
	b, _ := Bundled()
	if c.Remote() || len(c.Snapshot()) != len(b) {
		t.Fatal("corrupt cache must fall back to bundled")
	}
}

func TestCacheFailedRefreshKeepsDocument(t *testing.T) {
	srv := &bodyServer{status: 200, body: remoteBody}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	dir := t.TempDir()
	c := newCached(t, hs.URL, dir)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv.set(500, "boom")
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if _, ok := c.Snapshot()["r"]; !ok {
		t.Fatal("failed refresh dropped the document")
	}
	if cd, ok := (diskCache{dir}).Load(hs.URL); !ok || string(cd.Body) != remoteBody {
		t.Fatal("failed refresh changed the cache")
	}
}
