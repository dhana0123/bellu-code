package bskgcache

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/graph"
)

// refreshLooker answers every lookup with the current scripted body.
type refreshLooker struct {
	mu   sync.Mutex
	body []byte
}

func (l *refreshLooker) set(b []byte) { l.mu.Lock(); l.body = b; l.mu.Unlock() }

func (l *refreshLooker) AffectedPackages(context.Context, string) (bskg.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bskg.Result{Body: l.body}, nil
}

var refreshIDPool = []string{
	"CVE-2021-0001", "CVE-2021-0002", "CVE-2022-1111", "CVE-2023-9999",
	"GHSA-aaaa-bbbb-cccc", "GHSA-dddd-eeee-ffff", "GHSA-gggg-hhhh-iiii",
}

func refreshAnswer(t *rapid.T, label string) []string {
	return rapid.SliceOfNDistinct(rapid.SampledFrom(refreshIDPool), 0, len(refreshIDPool),
		func(s string) string { return s }).Draw(t, label)
}

func refreshBody(ids []string) []byte {
	type v struct {
		ID       string `json:"id"`
		Severity string `json:"severity"`
	}
	vs := make([]v, 0, len(ids))
	for _, id := range ids {
		vs = append(vs, v{ID: id, Severity: "high"})
	}
	b, _ := json.Marshal(map[string]any{"vulnerabilities": vs})
	return b
}

// refreshLinked returns the sorted ids of the vulnerabilities the package links to.
func refreshLinked(t *rapid.T, e graph.Engine, pkg graph.EntityID) []string {
	ctx := context.Background()
	pg, err := e.Query().Neighbors(ctx, pkg, graph.NeighborOpts{
		Direction: graph.DirOut, RelationType: "has_vulnerability", Depth: 1,
		Paging: graph.Paging{PageSize: graph.MaxPageSize},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, edge := range pg.Items {
		ent, err := e.Query().Entity(ctx, edge.To, nil)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := ent.Attributes["id"].(string)
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Feature: bellu-code-clean-rebuild, Property 39: BSKG refresh replaces links
// **Validates: Requirements 15.4**
func TestRefreshReplacesLinksProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		first := refreshAnswer(rt, "first")
		second := refreshAnswer(rt, "second")

		e := openEngine(t)
		seedPackage(t, e, "pkg:npm/lodash@4.17.21")
		now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		lk := &refreshLooker{}
		c := New(Options{
			Engine: e, Looker: lk, Now: func() time.Time { return now },
			Config: Config{Key: testKey, RequestsPerMinute: 6000, TTL: time.Hour},
		})

		pg, err := e.Query().Find(context.Background(), graph.FindQuery{Type: "package"})
		if err != nil || len(pg.Items) != 1 {
			rt.Fatalf("package lookup: %v, %d items", err, len(pg.Items))
		}
		pkg := pg.Items[0].ID

		lk.set(refreshBody(first))
		c.RunOnce(context.Background())
		want1 := append([]string{}, first...)
		sort.Strings(want1)
		if got := refreshLinked(rt, e, pkg); !equalStrings(got, want1) {
			rt.Fatalf("after first answer: links = %v, want %v", got, want1)
		}

		now = now.Add(2 * time.Hour) // past the TTL, so the package is due again
		lk.set(refreshBody(second))
		c.RunOnce(context.Background())
		want2 := append([]string{}, second...)
		sort.Strings(want2)
		if got := refreshLinked(rt, e, pkg); !equalStrings(got, want2) {
			rt.Fatalf("after second answer: links = %v, want %v", got, want2)
		}
	})
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
