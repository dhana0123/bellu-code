package bskgcache

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph/batch"
)

// contentsRequest is one request as the BSKG server saw it.
type contentsRequest struct {
	method string
	path   string
	query  string
	header http.Header
	body   []byte
}

type contentsRecorder struct {
	mu   sync.Mutex
	reqs []contentsRequest
}

func (r *contentsRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.reqs = append(r.reqs, contentsRequest{req.Method, req.URL.EscapedPath(), req.URL.RawQuery, req.Header.Clone(), body})
	r.mu.Unlock()
	_, _ = io.WriteString(w, `{"graph":{"version":"1"},"vulnerabilities":[]}`)
}

// contentsHeaderAllowed lists the header names a BSKG request may carry. The
// Go HTTP client adds User-Agent and Accept-Encoding on its own.
var contentsHeaderAllowed = map[string]bool{
	"Authorization": true, "Accept": true, "User-Agent": true, "Accept-Encoding": true,
}

// contentsToken draws a marker that cannot occur in a purl (upper case, with a
// prefix), so any appearance in a request is a leak.
func contentsToken(rt *rapid.T, label string) string {
	return "LEAK" + rapid.StringMatching(`[A-Z0-9]{6,12}`).Draw(rt, label)
}

// Feature: bellu-code-clean-rebuild, Property 42: BSKG requests carry only package identifiers
//
// **Validates: Requirements 15.11**
func TestPropertyBSKGRequestsCarryOnlyPackageIdentifiers(t *testing.T) {
	const key = "privacy-test-key-0123456789"
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		eng, closeEng := reuseOpen(t)
		defer closeEng()

		n := rapid.IntRange(1, 6).Draw(rt, "packages")
		wantPurls := map[string]bool{}
		var leaks []string
		var ents []batch.Entity
		for i := 0; i < n; i++ {
			eco := rapid.SampledFrom([]string{"npm", "pypi", "golang", "cargo"}).Draw(rt, "eco")
			name := rapid.StringMatching(`[a-z][a-z0-9]{2,10}`).Draw(rt, "name")
			ver := rapid.StringMatching(`[0-9]\.[0-9]{1,2}\.[0-9]{1,2}`).Draw(rt, "version")
			base := "pkg:" + eco + "/" + name
			wantPurls[base] = true
			path, repo, host := contentsToken(rt, "path"), contentsToken(rt, "repo"), contentsToken(rt, "host")
			finding, cloud := contentsToken(rt, "finding"), contentsToken(rt, "cloud")
			leaks = append(leaks, path, repo, host, finding, cloud)
			ents = append(ents, batch.Entity{
				Type:     "package",
				Identity: map[string]string{"connection": "local", "scope": repo, "purl": base + "@" + ver},
				Attributes: map[string]any{
					"name": name, "version": ver, "ecosystem": eco,
					"path": "/home/" + path + "/src", "repository": repo, "host": host,
					"finding": finding, "cloud_resource": "arn:aws:s3:::" + cloud,
				},
			})
		}
		if _, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: "test/packages", Entities: ents}); err != nil {
			rt.Fatal(err)
		}

		rec := &contentsRecorder{}
		srv := httptest.NewServer(rec)
		defer srv.Close()
		c := New(Options{
			Engine: eng, Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
			Config: Config{URL: srv.URL, Key: key, RequestsPerMinute: 60000},
		})
		c.RunOnce(ctx)

		rec.mu.Lock()
		defer rec.mu.Unlock()
		if len(rec.reqs) != len(wantPurls) {
			rt.Fatalf("requests = %d, want %d", len(rec.reqs), len(wantPurls))
		}
		for _, r := range rec.reqs {
			if r.method != http.MethodGet || len(r.body) != 0 || r.query != "" {
				rt.Fatalf("request %s %s?%s body %q", r.method, r.path, r.query, r.body)
			}
			rest, ok := strings.CutPrefix(r.path, "/v1/packages/")
			if !ok {
				rt.Fatalf("unexpected path %s", r.path)
			}
			purl, err := url.PathUnescape(rest)
			if err != nil || !wantPurls[purl] {
				rt.Fatalf("path carries %q, want one of the versionless purls %v", purl, wantPurls)
			}
			var all strings.Builder
			all.WriteString(r.path + "?" + r.query + string(r.body))
			for name, vals := range r.header {
				if !contentsHeaderAllowed[name] {
					rt.Fatalf("unexpected header %s", name)
				}
				all.WriteString(strings.Join(vals, ","))
			}
			if got := r.header.Get("Authorization"); got != "Bearer "+key {
				rt.Fatalf("Authorization header = %q", got)
			}
			for _, leak := range leaks {
				if strings.Contains(strings.ToUpper(all.String()), leak) {
					rt.Fatalf("request leaks %s", leak)
				}
			}
		}
	})
}
