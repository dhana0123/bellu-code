package bskgcache

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
)

// reuseLooker answers every lookup from a table the test changes between runs
// and records which purls were requested.
type reuseLooker struct {
	mu       sync.Mutex
	answer   []string // vulnerability ids returned for every purl
	requests []string
}

func (l *reuseLooker) AffectedPackages(_ context.Context, purl string) (bskg.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests = append(l.requests, purl)
	body := `{"vulnerabilities":[`
	for i, id := range l.answer {
		if i > 0 {
			body += ","
		}
		if len(id) > 3 && id[:4] == "CVE-" {
			body += `{"cveID":"` + id + `","severity":"HIGH","description":"d"}`
		} else {
			body += `{"id":"` + id + `","severity":"low","summary":"s"}`
		}
	}
	return bskg.Result{Body: []byte(body + `]}`)}, nil
}

func (l *reuseLooker) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.requests
	l.requests = nil
	sort.Strings(r)
	return r
}

var (
	reuseNames = []string{"pkg:npm/lodash", "pkg:npm/express", "pkg:pypi/requests"}
	reuseVulns = []string{"CVE-2021-0001", "CVE-2022-0002", "GHSA-aaaa-bbbb-cccc", "GHSA-dddd-eeee-ffff"}
)

func reuseOpen(t *testing.T) (graph.Engine, func()) {
	dir, err := os.MkdirTemp("", "bskgreuse")
	if err != nil {
		t.Fatal(err)
	}
	e, err := graph.Open(context.Background(), graph.Config{
		Enabled: true, Dir: filepath.Join(dir, "g"),
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	return e, func() { e.Close(context.Background()); os.RemoveAll(dir) }
}

// Feature: bellu-code-clean-rebuild, Property 38: BSKG cache reuse and expiry
//
// **Validates: Requirements 15.1, 15.2, 15.3**
func TestPropertyBSKGCacheReuseAndExpiry(t *testing.T) {
	const ttl = 24 * time.Hour
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		eng, closeEng := reuseOpen(t)
		defer closeEng()
		clock := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		looker := &reuseLooker{}
		c := New(Options{
			Engine: eng, Looker: looker, Now: func() time.Time { return clock },
			Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
			Config: Config{Key: "reuse-test-key-0123456789", TTL: ttl, RequestsPerMinute: 60000, BatchSize: 5},
		})

		lastFetch := map[string]time.Time{} // model: versionless purl -> last successful lookup
		known := map[string]bool{}
		version := 0
		var observed []batch.Entity

		steps := rapid.IntRange(1, 12).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			switch rapid.IntRange(0, 2).Draw(rt, "op") {
			case 0: // observe a package at some version
				name := rapid.SampledFrom(reuseNames).Draw(rt, "name")
				version++
				purl := name + "@1.0." + string(rune('a'+version%26)) + string(rune('a'+version/26))
				// The collector replaces its own scope, so re-send every package.
				observed = append(observed, batch.Entity{
					Type:       "package",
					Identity:   map[string]string{"connection": "local", "scope": "repo", "purl": purl},
					Attributes: map[string]any{"name": purl},
				})
				_, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: "test/packages", Entities: observed})
				if err != nil {
					rt.Fatal(err)
				}
				known[name] = true
			case 1: // clock advance, with TTL boundary values included
				d := rapid.OneOf(
					rapid.SampledFrom([]time.Duration{ttl - time.Second, ttl, ttl + time.Second}),
					rapid.Custom(func(rt *rapid.T) time.Duration {
						return time.Duration(rapid.IntRange(0, 60*60).Draw(rt, "mins")) * time.Minute
					}),
				).Draw(rt, "advance")
				clock = clock.Add(d)
			case 2: // fake BSKG answer, possibly empty
				looker.answer = rapid.SliceOfNDistinct(rapid.SampledFrom(reuseVulns), 0, 4, func(s string) string { return s }).Draw(rt, "answer")
			}

			// A sweep and drain sends a request exactly for the due packages.
			var want []string
			for name := range known {
				if last, ok := lastFetch[name]; !ok || clock.Sub(last) >= ttl {
					want = append(want, name)
				}
			}
			sort.Strings(want)
			looker.take()
			c.RunOnce(ctx)
			got := looker.take()
			if len(got) != len(want) {
				rt.Fatalf("requests = %v, want %v (clock %s)", got, want, clock)
			}
			for j := range got {
				if got[j] != want[j] {
					rt.Fatalf("requests = %v, want %v", got, want)
				}
			}
			for _, name := range want {
				lastFetch[name] = clock
			}
			if len(want) > 0 {
				reuseCheckGraph(rt, eng, want, looker.answer, clock)
			}
		}
	})
}

// reuseCheckGraph verifies the cached result of the packages fetched at now.
func reuseCheckGraph(rt *rapid.T, eng graph.Engine, purls, answer []string, now time.Time) {
	ctx := context.Background()
	stamp := now.UTC().Format(time.RFC3339Nano)
	q := eng.Query()

	lookups, err := q.Find(ctx, graph.FindQuery{Type: "bskg_lookup"})
	if err != nil {
		rt.Fatal(err)
	}
	for _, p := range purls {
		found := false
		for _, e := range lookups.Items {
			if e.Attributes["purl"] == p {
				found = true
				if n, _ := e.Attributes["count"].(float64); int(n) != len(answer) {
					if ni, ok := e.Attributes["count"].(int64); !ok || int(ni) != len(answer) {
						rt.Fatalf("lookup %s count = %v, want %d", p, e.Attributes["count"], len(answer))
					}
				}
				if e.Attributes["fetched_at"] != stamp {
					rt.Fatalf("lookup %s fetched_at = %v, want %s", p, e.Attributes["fetched_at"], stamp)
				}
			}
		}
		if !found {
			rt.Fatalf("no lookup entity for %s (answer %v)", p, answer)
		}
	}

	want := map[string]bool{}
	for _, id := range answer {
		want[id] = true
	}
	pkgs, err := q.Find(ctx, graph.FindQuery{Type: "package"})
	if err != nil {
		rt.Fatal(err)
	}
	fetched := map[string]bool{}
	for _, p := range purls {
		fetched[p] = true
	}
	for _, pk := range pkgs.Items {
		raw, _ := pk.Attributes["purl"].(string)
		if !fetched[bskg.StripPurlVersion(raw)] {
			continue
		}
		edges, err := q.Neighbors(ctx, pk.ID, graph.NeighborOpts{Direction: "out", RelationType: "has_vulnerability"})
		if err != nil {
			rt.Fatal(err)
		}
		linked := map[string]bool{}
		for _, ed := range edges.Items {
			v, err := q.Entity(ctx, ed.To, nil)
			if err != nil {
				rt.Fatal(err)
			}
			if v.Type != "cve" && v.Type != "advisory" {
				rt.Fatalf("linked entity type %q", v.Type)
			}
			if v.Attributes["source"] != "bskg" || v.Attributes["fetched_at"] == nil || v.Attributes["fetched_at"] == "" {
				rt.Fatalf("vulnerability %v lacks source/fetched_at: %v", v.ID, v.Attributes)
			}
			id, _ := v.Attributes["id"].(string)
			if want[id] && v.Attributes["fetched_at"] != stamp {
				rt.Fatalf("vulnerability %s fetched_at = %v, want %s", id, v.Attributes["fetched_at"], stamp)
			}
			linked[id] = true
		}
		for id := range want {
			if !linked[id] {
				rt.Fatalf("package %s not linked to %s", raw, id)
			}
		}
	}
}
