package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg/bskgtest"
	"github.com/dhana0123/bellu-code/internal/bskgcache"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
)

type bskgExpected struct {
	Links []struct {
		Package string   `json:"package"`
		CVEs    []string `json:"cves"`
		Source  string   `json:"source"`
	} `json:"links"`
	FetchTimeRequired bool `json:"fetch_time_required"`
	RequestLog        struct {
		Method                 string   `json:"method"`
		PathPrefix             string   `json:"path_prefix"`
		OnlyPackageIdentifiers bool     `json:"only_package_identifiers"`
		ForbiddenQueryKeys     []string `json:"forbidden_query_keys"`
	} `json:"request_log"`
}

// fixtureBSKG serves the fixture packages and CVE records at
// GET /v1/packages/{purl} and records every request.
type fixtureBSKG struct {
	pkgs map[string][]json.RawMessage // versionless purl -> CVE records
	mu   sync.Mutex
	reqs []bskgtest.RecordedRequest
}

func (f *fixtureBSKG) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := r.Header.Clone()
	_, auth := h["Authorization"]
	h.Del("Authorization")
	f.mu.Lock()
	f.reqs = append(f.reqs, bskgtest.RecordedRequest{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.Query(), Header: h, AuthPresent: auth})
	f.mu.Unlock()

	const prefix = "/v1/packages/"
	esc := r.URL.EscapedPath()
	if r.Method != http.MethodGet || !strings.HasPrefix(esc, prefix) {
		http.NotFound(w, r)
		return
	}
	purl, err := url.PathUnescape(strings.TrimPrefix(esc, prefix))
	vulns, ok := f.pkgs[purl]
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"graph":           map[string]any{"version": "rev-fixture-1", "buildState": "ready", "buildMode": "full"},
		"vulnerabilities": vulns,
	})
}

func (f *fixtureBSKG) requests() []bskgtest.RecordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bskgtest.RecordedRequest(nil), f.reqs...)
}

// TestParityBSKG runs the BSKG cache collector against a local server holding
// the fixture packages and CVEs, then checks the package to CVE links, their
// source, the fetch times and the request log against bskg/expected.json.
func TestParityBSKG(t *testing.T) {
	ctx := context.Background()
	var exp bskgExpected
	readJSON(t, "bskg/expected.json", &exp)
	var pk struct {
		Packages []struct {
			Purl, Version   string
			Vulnerabilities []string
		} `json:"packages"`
	}
	readJSON(t, "bskg/packages.json", &pk)
	var vs struct {
		Vulnerabilities []json.RawMessage `json:"vulnerabilities"`
	}
	readJSON(t, "bskg/vulnerabilities.json", &vs)
	records := map[string]json.RawMessage{}
	for _, raw := range vs.Vulnerabilities {
		var id struct {
			CVEID string `json:"cveID"`
		}
		if err := json.Unmarshal(raw, &id); err != nil {
			t.Fatal(err)
		}
		records[id.CVEID] = raw
	}
	fx := &fixtureBSKG{pkgs: map[string][]json.RawMessage{}}
	for _, p := range pk.Packages {
		for _, c := range p.Vulnerabilities {
			raw, ok := records[c]
			if !ok {
				t.Fatalf("fixture package %s names unknown %s", p.Purl, c)
			}
			fx.pkgs[p.Purl] = append(fx.pkgs[p.Purl], raw)
		}
	}
	srv := httptest.NewServer(fx)
	defer srv.Close()

	eng, err := graph.Open(ctx, graph.Config{Enabled: true, Dir: filepath.Join(t.TempDir(), "g"), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close(ctx) })
	// The graph holds versioned purls; the request must not carry the version.
	seed := batch.Batch{Collector: "parity/packages"}
	for _, p := range pk.Packages {
		purl := p.Purl + "@" + p.Version
		seed.Entities = append(seed.Entities, batch.Entity{
			Type:       "package",
			Identity:   map[string]string{"connection": "local", "scope": "parity", "purl": purl},
			Attributes: map[string]any{"name": purl, "purl": purl},
		})
	}
	if _, err := eng.Ingest().Apply(ctx, seed); err != nil {
		t.Fatal(err)
	}

	before := time.Now().Add(-time.Second)
	c := bskgcache.New(bskgcache.Options{
		Engine: eng, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: bskgcache.Config{URL: srv.URL, Key: "parity-key-0123456789", RequestsPerMinute: 600},
	})
	c.RunOnce(ctx)
	after := time.Now().Add(time.Second)

	q := eng.Query()
	pkgs, err := q.Find(ctx, graph.FindQuery{Type: "package"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range exp.Links {
		var got []string
		for _, pe := range pkgs.Items {
			if !strings.HasPrefix(fmt.Sprint(pe.Attributes["purl"]), want.Package+"@") {
				continue
			}
			edges, err := q.Neighbors(ctx, pe.ID, graph.NeighborOpts{Direction: graph.DirOut, RelationType: "has_vulnerability"})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range edges.Items {
				ce, err := q.Entity(ctx, e.To, nil)
				if err != nil {
					t.Fatal(err)
				}
				if ce.Attributes["source"] != want.Source {
					t.Errorf("%s: source = %v, want %q", ce.Attributes["id"], ce.Attributes["source"], want.Source)
				}
				if exp.FetchTimeRequired {
					at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(ce.Attributes["fetched_at"]))
					if err != nil || at.Before(before) || at.After(after) {
						t.Errorf("%s: fetched_at = %v (%v), want a time during the run", ce.Attributes["id"], ce.Attributes["fetched_at"], err)
					}
				}
				got = append(got, fmt.Sprint(ce.Attributes["id"]))
			}
		}
		sort.Strings(got)
		wantCVEs := append([]string(nil), want.CVEs...)
		sort.Strings(wantCVEs)
		if !reflect.DeepEqual(got, wantCVEs) {
			t.Errorf("%s links to %v, want %v", want.Package, got, wantCVEs)
		}
	}
	if exp.FetchTimeRequired {
		looks, err := q.Find(ctx, graph.FindQuery{Type: "bskg_lookup"})
		if err != nil || len(looks.Items) != len(exp.Links) {
			t.Errorf("bskg_lookup entities = %d (%v), want %d", len(looks.Items), err, len(exp.Links))
		}
		for _, l := range looks.Items {
			if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(l.Attributes["fetched_at"])); err != nil {
				t.Errorf("lookup %v has no fetch time", l.Attributes["purl"])
			}
		}
	}

	// Request log: one GET per versionless package, nothing else.
	reqs := fx.requests()
	if len(reqs) != len(exp.Links) {
		t.Errorf("requests = %d, want %d", len(reqs), len(exp.Links))
	}
	al := bskgtest.AllowList{Rules: []bskgtest.Rule{{Method: exp.RequestLog.Method, Path: exp.RequestLog.PathPrefix + "{purl}"}}}
	for _, v := range al.Violations(reqs) {
		t.Errorf("BSKG request outside the allow-list: %s", v)
	}
	known := map[string]bool{}
	for _, l := range exp.Links {
		known[l.Package] = true
	}
	for _, r := range reqs {
		if !strings.HasPrefix(r.Path, exp.RequestLog.PathPrefix) {
			t.Errorf("request path %q does not start with %q", r.Path, exp.RequestLog.PathPrefix)
		}
		if exp.RequestLog.OnlyPackageIdentifiers {
			id, err := url.PathUnescape(strings.TrimPrefix(r.Path, exp.RequestLog.PathPrefix))
			if err != nil || !known[id] {
				t.Errorf("request path carries %q, not a fixture package identifier", id)
			}
		}
		for _, k := range exp.RequestLog.ForbiddenQueryKeys {
			if _, ok := r.Query[k]; ok {
				t.Errorf("request %s sends forbidden query key %q", r.Path, k)
			}
		}
		if !r.AuthPresent {
			t.Errorf("request %s has no Authorization header", r.Path)
		}
	}
}
