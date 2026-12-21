package vulnsource

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
)

type fakeOSV struct {
	results  []osv.QueryResult
	vulns    map[string]osv.Vuln
	verrs    map[string]error
	queries  int
	lastSent []osv.Query
}

func (f *fakeOSV) QueryBatch(_ context.Context, qs []osv.Query) ([]osv.QueryResult, error) {
	f.queries++
	f.lastSent = qs
	out := make([]osv.QueryResult, len(qs))
	for i := range qs {
		if i < len(f.results) {
			out[i] = f.results[i]
		}
	}
	return out, nil
}

func (f *fakeOSV) GetVulns(_ context.Context, ids []string) (map[string]osv.Vuln, map[string]error, error) {
	return f.vulns, f.verrs, nil
}

type memCache struct{ m map[string]CacheEntry }

func ck(e, n, v string) string { return e + "|" + n + "|" + v }
func (c *memCache) Get(_ context.Context, e, n, v, s string) (CacheEntry, bool, error) {
	x, ok := c.m[ck(e, n, v)]
	return x, ok, nil
}
func (c *memCache) Upsert(_ context.Context, e CacheEntry) error {
	c.m[ck(e.Ecosystem, e.Name, e.Version)] = e
	return nil
}

var t0 = time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

func newTest(f *fakeOSV, c *memCache, online bool) *Checker {
	return NewChecker(CheckerDeps{OSV: f, Cache: c, Now: func() time.Time { return t0 }, Online: func() bool { return online }})
}

func pk(t, n, v string) Package {
	return Package{Ecosystem: t, Name: n, Version: v, Purl: "pkg:" + t + "/" + n + "@" + v}
}

func vulnFor(id, eco, name, fixed string) osv.Vuln {
	var v osv.Vuln
	v.ID, v.Summary, v.Aliases = id, "sum "+id, []string{"CVE-1"}
	var a osv.Affected
	a.Package.Name, a.Package.Ecosystem = name, eco
	a.Ranges = append(a.Ranges, struct {
		Events []struct {
			Fixed string `json:"fixed"`
		} `json:"events"`
	}{Events: []struct {
		Fixed string `json:"fixed"`
	}{{Fixed: fixed}}})
	v.Affected = []osv.Affected{a}
	return v
}

func cacheRow(p Package, at time.Time, advs []Advisory) CacheEntry {
	raw, _ := json.Marshal(advs)
	eco, _ := osv.Ecosystem(p.Ecosystem)
	return CacheEntry{Ecosystem: eco, Name: p.Name, Version: p.Version, Source: "basic", FetchedAt: at.UnixMilli(), Advisories: raw}
}

func TestUnsupportedEcosystemSendsNothing(t *testing.T) {
	f := &fakeOSV{}
	out := newTest(f, &memCache{m: map[string]CacheEntry{}}, true).Check(context.Background(), []Package{pk("deb", "x", "1")})
	if f.queries != 0 || len(out.Gaps) != 1 || out.Gaps[0].Cause != GapUnsupportedEcosys {
		t.Fatalf("%+v queries=%d", out, f.queries)
	}
}

func TestOSVSuccessFindingAndCache(t *testing.T) {
	f := &fakeOSV{
		results: []osv.QueryResult{{IDs: []string{"GHSA-1"}}, {}},
		vulns:   map[string]osv.Vuln{"GHSA-1": vulnFor("GHSA-1", "npm", "a", "1.2.0")},
	}
	c := &memCache{m: map[string]CacheEntry{}}
	out := newTest(f, c, true).Check(context.Background(), []Package{pk("npm", "a", "1.0.0"), pk("npm", "b", "1.0.0")})
	if len(out.Findings) != 1 || len(out.Clean) != 1 || len(out.Gaps) != 0 {
		t.Fatalf("%+v", out)
	}
	fd := out.Findings[0]
	if fd.Severity != "info" || fd.FromCache || !fd.FetchedAt.Equal(t0) {
		t.Fatalf("%+v", fd)
	}
	d := fd.Details()
	if d["risk"] != "unrated" || d["vuln_source"] != "basic" || d["from_cache"] != false {
		t.Fatalf("%v", d)
	}
	for _, k := range []string{"cvss", "cvss_vector", "epss", "kev", "severity"} {
		if _, ok := d[k]; ok {
			t.Fatalf("details has %s", k)
		}
	}
	if fv := d["fixed_versions"].([]string); len(fv) != 1 || fv[0] != "1.2.0" {
		t.Fatalf("%v", fv)
	}
	if len(c.m) != 2 {
		t.Fatalf("cache rows %d", len(c.m))
	}
}

func TestFreshCacheNoRequestAndFromCache(t *testing.T) {
	p := pk("npm", "a", "1.0.0")
	c := &memCache{m: map[string]CacheEntry{}}
	at := t0.Add(-time.Hour)
	e := cacheRow(p, at, []Advisory{{ID: "X-1", FixedVersions: []string{"2.0.0"}}})
	c.m[ck(e.Ecosystem, e.Name, e.Version)] = e
	f := &fakeOSV{}
	out := newTest(f, c, true).Check(context.Background(), []Package{p})
	if f.queries != 0 || len(out.Findings) != 1 || !out.Findings[0].FromCache || !out.Findings[0].FetchedAt.Equal(at) {
		t.Fatalf("%+v q=%d", out, f.queries)
	}
}

func TestOfflineUsesAnyAgeCacheElseGap(t *testing.T) {
	p, q := pk("npm", "a", "1"), pk("npm", "b", "1")
	c := &memCache{m: map[string]CacheEntry{}}
	e := cacheRow(p, t0.Add(-100*time.Hour), []Advisory{})
	c.m[ck(e.Ecosystem, e.Name, e.Version)] = e
	f := &fakeOSV{}
	out := newTest(f, c, false).Check(context.Background(), []Package{p, q})
	if f.queries != 0 || len(out.Clean) != 1 || len(out.Gaps) != 1 || out.Gaps[0].Cause != GapOnlineLookupsOff {
		t.Fatalf("%+v", out)
	}
}

func failRes(c osv.Cause) osv.QueryResult {
	return osv.QueryResult{Err: &osv.Error{Cause: c, Err: errors.New("x")}}
}

func TestFailureFallbackToStaleCache(t *testing.T) {
	p := pk("npm", "a", "1")
	c := &memCache{m: map[string]CacheEntry{}}
	at := t0.Add(-48 * time.Hour)
	e := cacheRow(p, at, []Advisory{{ID: "X-1"}})
	c.m[ck(e.Ecosystem, e.Name, e.Version)] = e
	f := &fakeOSV{results: []osv.QueryResult{failRes(osv.CauseOSVError)}}
	out := newTest(f, c, true).Check(context.Background(), []Package{p})
	if f.queries != 1 || len(out.Findings) != 1 || !out.Findings[0].FromCache || !out.Findings[0].FetchedAt.Equal(at) {
		t.Fatalf("%+v", out)
	}
}

func TestGapCauses(t *testing.T) {
	cases := []struct {
		name string
		res  []osv.QueryResult
		want []string
	}{
		{"all timeout", []osv.QueryResult{failRes(osv.CauseTimeout), failRes(osv.CauseTimeout)}, []string{GapNetworkUnavailable, GapNetworkUnavailable}},
		{"mixed net", []osv.QueryResult{failRes(osv.CauseTimeout), failRes(osv.CauseConnection)}, []string{GapNetworkUnavailable, GapNetworkUnavailable}},
		{"osv error", []osv.QueryResult{failRes(osv.CauseOSVError), failRes(osv.CauseOSVError)}, []string{GapOSVError, GapOSVError}},
		{"partial", []osv.QueryResult{failRes(osv.CauseTimeout), {}}, []string{GapTimeout}},
		{"partial conn", []osv.QueryResult{failRes(osv.CauseConnection), {}}, []string{GapConnectionFailure}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeOSV{results: tc.res}
			pkgs := []Package{pk("npm", "a", "1"), pk("npm", "b", "1")}
			out := newTest(f, &memCache{m: map[string]CacheEntry{}}, true).Check(context.Background(), pkgs)
			if len(out.Gaps) != len(tc.want) {
				t.Fatalf("%+v", out)
			}
			for i, g := range out.Gaps {
				if g.Cause != tc.want[i] {
					t.Fatalf("gap %d = %s want %s", i, g.Cause, tc.want[i])
				}
			}
			if len(out.Gaps)+len(out.Clean)+len(out.Findings) != len(pkgs) {
				t.Fatal("package unaccounted")
			}
		})
	}
}

func TestAdvisoryFetchFailureIsGapNotClean(t *testing.T) {
	f := &fakeOSV{
		results: []osv.QueryResult{{IDs: []string{"GHSA-1"}}},
		verrs:   map[string]error{"GHSA-1": &osv.Error{Cause: osv.CauseOSVError, Err: errors.New("x")}},
	}
	out := newTest(f, &memCache{m: map[string]CacheEntry{}}, true).Check(context.Background(), []Package{pk("npm", "a", "1")})
	if len(out.Gaps) != 1 || out.Gaps[0].Cause != GapOSVError || len(out.Clean) != 0 {
		t.Fatalf("%+v", out)
	}
}
