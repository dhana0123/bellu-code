package vulnsource

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
	"pgregory.net/rapid"
)

// p4OSV is a scripted OSVClient: per package name it either answers with a
// fixed list of advisory ids or fails with an OSV error; when down is set the
// whole batch fails with a connection failure.
type p4OSV struct {
	down    bool
	script  map[string][]string // name -> ids
	failPkg map[string]bool     // name -> per-package OSV error
	asked   []string
}

func (f *p4OSV) QueryBatch(_ context.Context, qs []osv.Query) ([]osv.QueryResult, error) {
	for _, q := range qs {
		f.asked = append(f.asked, q.Name)
	}
	if f.down {
		return nil, &osv.Error{Cause: osv.CauseConnection, Err: fmt.Errorf("down")}
	}
	out := make([]osv.QueryResult, len(qs))
	for i, q := range qs {
		if f.failPkg[q.Name] {
			out[i].Err = &osv.Error{Cause: osv.CauseOSVError, Status: 500}
			continue
		}
		out[i].IDs = f.script[q.Name]
	}
	return out, nil
}

func (f *p4OSV) GetVulns(_ context.Context, ids []string) (map[string]osv.Vuln, map[string]error, error) {
	m := map[string]osv.Vuln{}
	for _, id := range ids {
		var v osv.Vuln
		v.ID = id
		m[id] = v
	}
	return m, nil, nil
}

type p4Entry struct {
	at  time.Time
	ids []string
}

var p4Seq int

func TestProperty4CacheModel(t *testing.T) {
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := NewCache(db)
	ecos := []string{"npm", "pypi", "golang", "cargo"}

	// Feature: onboarding-and-vuln-sources, Property 4: Cache model
	// Validates: Requirements 10.1, 10.4, 10.7, 11.1, 11.2, 11.3, 11.6, 11.8, 11.9
	rapid.Check(t, func(rt *rapid.T) {
		p4Seq++
		prefix := fmt.Sprintf("p4-%d-", p4Seq) // distinct keys per iteration share one DB
		n := rapid.IntRange(1, 5).Draw(rt, "pool")
		pool := make([]Package, n)
		for i := range pool {
			e := ecos[rapid.IntRange(0, len(ecos)-1).Draw(rt, "eco")]
			name := fmt.Sprintf("%s%d", prefix, i)
			pool[i] = Package{Ecosystem: e, Name: name, Version: "1.0.0", Purl: "pkg:" + e + "/" + name + "@1.0.0"}
		}
		ecoOf := func(p Package) string { s, _ := osv.Ecosystem(p.Ecosystem); return s }

		now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
		model := map[string]p4Entry{}
		ages := []time.Duration{0, time.Millisecond, 24*time.Hour - time.Millisecond, 24 * time.Hour, 24*time.Hour + time.Millisecond, 100 * time.Hour}
		for _, p := range pool {
			if !rapid.Bool().Draw(rt, "seed") {
				continue
			}
			at := now.Add(-ages[rapid.IntRange(0, len(ages)-1).Draw(rt, "age")])
			ids := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"A-1", "B-2", "C-3"}), 0, 3, func(s string) string { return s }).Draw(rt, "seedids")
			sort.Strings(ids)
			advs := []Advisory{}
			for _, id := range ids {
				advs = append(advs, Advisory{ID: id, Aliases: []string{}, FixedVersions: []string{}})
			}
			if err := cache.Upsert(ctx, cacheRow(p, at, advs)); err != nil {
				rt.Fatal(err)
			}
			model[p.Name] = p4Entry{at: at, ids: ids}
		}

		steps := rapid.IntRange(1, 6).Draw(rt, "steps")
		deltas := []time.Duration{0, time.Millisecond, 24*time.Hour - time.Millisecond, 24 * time.Hour, 25 * time.Hour}
		for s := 0; s < steps; s++ {
			now = now.Add(deltas[rapid.IntRange(0, len(deltas)-1).Draw(rt, "delta")])
			online := rapid.Bool().Draw(rt, "online")
			down := rapid.Bool().Draw(rt, "down")
			sub := rapid.SliceOfNDistinct(rapid.IntRange(0, n-1), 1, n, func(i int) int { return i }).Draw(rt, "subset")
			fake := &p4OSV{down: down, script: map[string][]string{}, failPkg: map[string]bool{}}
			var pkgs []Package
			for _, i := range sub {
				p := pool[i]
				pkgs = append(pkgs, p)
				ids := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"A-1", "B-2", "C-3"}), 0, 3, func(s string) string { return s }).Draw(rt, "ids")
				sort.Strings(ids)
				fake.script[p.Name] = ids
				fake.failPkg[p.Name] = rapid.IntRange(0, 4).Draw(rt, "fail") == 0
			}

			wantAsked := []string{}
			type want struct {
				gap       string
				ids       []string
				fetchedAt time.Time
				fromCache bool
			}
			wants := map[string]want{}
			for _, p := range pkgs {
				e, have := model[p.Name]
				switch {
				case have && now.Sub(e.at) < CacheFreshFor:
					wants[p.Name] = want{ids: e.ids, fetchedAt: e.at, fromCache: true}
				case !online:
					if have {
						wants[p.Name] = want{ids: e.ids, fetchedAt: e.at, fromCache: true}
					} else {
						wants[p.Name] = want{gap: GapOnlineLookupsOff}
					}
				default:
					wantAsked = append(wantAsked, p.Name)
				}
			}
			// Requested packages: resolve per network state.
			for _, name := range wantAsked {
				e, have := model[name]
				switch {
				case !down && !fake.failPkg[name]:
					ids := fake.script[name]
					model[name] = p4Entry{at: now, ids: ids}
					wants[name] = want{ids: ids, fetchedAt: now}
				case have:
					wants[name] = want{ids: e.ids, fetchedAt: e.at, fromCache: true}
				case down:
					wants[name] = want{gap: GapNetworkUnavailable}
				default:
					wants[name] = want{gap: GapOSVError}
				}
			}

			c := NewChecker(CheckerDeps{OSV: fake, Cache: cache, Now: func() time.Time { return now }, Online: func() bool { return online }})
			out := c.Check(ctx, pkgs)

			// Requests: only for non-fresh, online lookups.
			gotAsked := append([]string{}, fake.asked...)
			sort.Strings(gotAsked)
			sort.Strings(wantAsked)
			if len(gotAsked) != len(wantAsked) || (len(gotAsked) > 0 && !reflect.DeepEqual(gotAsked, wantAsked)) {
				rt.Fatalf("requests = %v, want %v", gotAsked, wantAsked)
			}

			gotGap := map[string]string{}
			for _, g := range out.Gaps {
				gotGap[g.Package.Name] = g.Cause
			}
			gotIDs := map[string][]string{}
			gotFinding := map[string]PackageFinding{}
			for _, f := range out.Findings {
				gotIDs[f.Package.Name] = append(gotIDs[f.Package.Name], f.Advisory.ID)
				gotFinding[f.Package.Name] = f
			}
			clean := map[string]bool{}
			for _, p := range out.Clean {
				clean[p.Name] = true
			}
			for _, p := range pkgs {
				w := wants[p.Name]
				if w.gap != "" {
					if gotGap[p.Name] != w.gap || clean[p.Name] || gotIDs[p.Name] != nil {
						rt.Fatalf("%s: want gap %s, got gap=%q clean=%v ids=%v", p.Name, w.gap, gotGap[p.Name], clean[p.Name], gotIDs[p.Name])
					}
					continue
				}
				if _, g := gotGap[p.Name]; g {
					rt.Fatalf("%s: unexpected gap %s", p.Name, gotGap[p.Name])
				}
				if len(w.ids) == 0 {
					if !clean[p.Name] || gotIDs[p.Name] != nil {
						rt.Fatalf("%s: want clean", p.Name)
					}
					continue
				}
				ids := append([]string{}, gotIDs[p.Name]...)
				sort.Strings(ids)
				if clean[p.Name] || !reflect.DeepEqual(ids, w.ids) {
					rt.Fatalf("%s: ids %v want %v", p.Name, ids, w.ids)
				}
				f := gotFinding[p.Name]
				if f.FromCache != w.fromCache || f.FetchedAt.UnixMilli() != w.fetchedAt.UnixMilli() {
					rt.Fatalf("%s: from_cache=%v fetched=%v want %v %v", p.Name, f.FromCache, f.FetchedAt, w.fromCache, w.fetchedAt)
				}
			}

			// Stored entries equal the model: replaced on success, never created
			// or changed on failure.
			for _, p := range pool {
				e, ok, err := cache.Get(ctx, ecoOf(p), p.Name, p.Version, "basic")
				if err != nil {
					rt.Fatal(err)
				}
				m, have := model[p.Name]
				if ok != have {
					rt.Fatalf("%s: entry present=%v want %v", p.Name, ok, have)
				}
				if !ok {
					continue
				}
				var advs []Advisory
				_ = json.Unmarshal(e.Advisories, &advs)
				ids := []string{}
				for _, a := range advs {
					ids = append(ids, a.ID)
				}
				if e.FetchedAt != m.at.UnixMilli() || !reflect.DeepEqual(ids, append([]string{}, m.ids...)) && !(len(ids) == 0 && len(m.ids) == 0) {
					rt.Fatalf("%s: stored %d %v want %d %v", p.Name, e.FetchedAt, ids, m.at.UnixMilli(), m.ids)
				}
			}
		}
	})
}
