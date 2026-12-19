package skill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"
)

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func snapshot(t testing.TB, dir string) map[string]string {
	out := map[string]string{}
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

type genFile struct {
	path    string
	body    []byte
	claimed string
	ok      bool
}

// Feature: skills-mcp-context-composer-parity, Property 1: Skill install succeeds exactly when every file is safe and every digest matches
// **Validates: Requirements 1.1, 1.2, 1.5, 1.6**
func TestProperty1SkillInstallIffSafeAndDigestsMatch(t *testing.T) {
	bodies := map[string][]byte{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	defer srv.Close()
	rapid.Check(t, func(rt *rapid.T) {
		for k := range bodies {
			delete(bodies, k)
		}
		cache := t.TempDir()
		n := rapid.IntRange(1, 66).Draw(rt, "n")
		var files []IndexFile
		want := n <= maxInstallFiles
		for i := 0; i < n; i++ {
			size := rapid.SampledFrom([]int{0, 1, 20, 100, maxFileBytes, maxFileBytes + 1}).Draw(rt, "size")
			if size > 1000 && rapid.IntRange(0, 9).Draw(rt, "bigGate") != 0 {
				size = 10
			}
			body := make([]byte, size)
			for j := range body {
				body[j] = byte('a' + (i+j)%26)
			}
			p := "f" + strconv.Itoa(i) + ".md"
			switch rapid.IntRange(0, 9).Draw(rt, "pathKind") {
			case 0:
				p = "../" + p
				want = false
			case 1:
				p = "/abs/" + p
				want = false
			case 2:
				p = "sub/../" + p
				want = false
			case 3:
				p = "sub/dir/" + p
			}
			claimed := digest(body)
			if rapid.IntRange(0, 9).Draw(rt, "badDigest") == 0 {
				claimed = digest(append([]byte("x"), body...))
				want = false
			}
			if size > maxFileBytes {
				want = false
			}
			urlPath := "/b" + strconv.Itoa(i)
			bodies[urlPath] = body
			files = append(files, IndexFile{Path: p, URL: srv.URL + urlPath, SHA256: claimed})
		}
		e := IndexEntry{Name: "demo", Version: "1.0.0", Files: files}
		before := snapshot(t, cache)
		dir, err := Install(context.Background(), srv.Client(), cache, e)
		if want {
			if err != nil {
				rt.Fatalf("expected success, got %v", err)
			}
			for i, f := range files {
				got, rerr := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
				if rerr != nil || digest(got) != f.SHA256 {
					rt.Fatalf("file %d not installed correctly: %v", i, rerr)
				}
			}
			return
		}
		if err == nil {
			rt.Fatal("expected failure")
		}
		if !errors.Is(err, ErrInvalid) {
			rt.Fatalf("expected ErrInvalid, got %v", err)
		}
		after := snapshot(t, cache)
		if len(before) != len(after) {
			rt.Fatalf("cache changed: %v -> %v", before, after)
		}
		for k, v := range before {
			if after[k] != v {
				rt.Fatalf("cache changed at %s", k)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 2: Cached version short-circuits the network
// **Validates: Requirements 1.3**
func TestInstallCachedMakesNoRequest(t *testing.T) {
	var hits atomic.Int32
	fail := atomic.Bool{}
	body := []byte("---\nname: demo\n---\nhi")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "boom", 500)
			return
		}
		w.Write(body)
	}))
	defer srv.Close()
	cache := t.TempDir()
	e := IndexEntry{Name: "demo", Version: "1", Files: []IndexFile{{Path: "SKILL.md", URL: srv.URL + "/a", SHA256: digest(body)}}}
	d1, err := Install(context.Background(), srv.Client(), cache, e)
	if err != nil || hits.Load() != 1 {
		t.Fatalf("first install: %v hits=%d", err, hits.Load())
	}
	fail.Store(true)
	d2, err := Install(context.Background(), srv.Client(), cache, e)
	if err != nil || d2 != d1 || hits.Load() != 1 {
		t.Fatalf("second install: %v dir=%s hits=%d", err, d2, hits.Load())
	}
}

func TestInstallRejectsHTTPAndFetchIndex(t *testing.T) {
	if _, err := FetchIndex(context.Background(), nil, "http://example.com/i.json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"name":"a","description":"d","version":"1","files":[]}]`))
	}))
	defer srv.Close()
	es, err := FetchIndex(context.Background(), srv.Client(), srv.URL)
	if err != nil || len(es) != 1 || es[0].Name != "a" {
		t.Fatalf("got %v %v", es, err)
	}
	e := IndexEntry{Name: "a", Version: "1", Files: []IndexFile{{Path: "SKILL.md", URL: "http://x/y", SHA256: "00"}}}
	if _, err := Install(context.Background(), nil, t.TempDir(), e); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}
