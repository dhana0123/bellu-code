package vulnsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
	"pgregory.net/rapid"
)

type p5Mode int

const (
	p5Answered p5Mode = iota
	p5Empty
	p5Timeout
	p5Conn
	p5OSVErr
)

type p5Key struct{ eco, name, version string }

// p5OSV answers each query from a script keyed by (ecosystem, name, version).
type p5OSV struct {
	modes   map[p5Key]p5Mode
	advs    map[p5Key][]string
	queried map[p5Key]bool
}

func (f *p5OSV) QueryBatch(_ context.Context, qs []osv.Query) ([]osv.QueryResult, error) {
	out := make([]osv.QueryResult, len(qs))
	for i, q := range qs {
		k := p5Key{q.Ecosystem, q.Name, q.Version}
		f.queried[k] = true
		switch f.modes[k] {
		case p5Answered:
			out[i].IDs = f.advs[k]
		case p5Empty:
		case p5Timeout:
			out[i].Err = &osv.Error{Cause: osv.CauseTimeout, Err: errors.New("t")}
		case p5Conn:
			out[i].Err = &osv.Error{Cause: osv.CauseConnection, Err: errors.New("c")}
		case p5OSVErr:
			out[i].Err = &osv.Error{Cause: osv.CauseOSVError, Status: 500}
		}
	}
	return out, nil
}

func (f *p5OSV) GetVulns(_ context.Context, ids []string) (map[string]osv.Vuln, map[string]error, error) {
	m := map[string]osv.Vuln{}
	for _, id := range ids {
		m[id] = osv.Vuln{ID: id, Summary: "s " + id}
	}
	return m, nil, nil
}

type p5Cache struct{ rows map[p5Key]CacheEntry }

func (c *p5Cache) Get(_ context.Context, eco, name, version, _ string) (CacheEntry, bool, error) {
	e, ok := c.rows[p5Key{eco, name, version}]
	return e, ok, nil
}

func (c *p5Cache) Upsert(_ context.Context, e CacheEntry) error {
	c.rows[p5Key{e.Ecosystem, e.Name, e.Version}] = e
	return nil
}

// Feature: onboarding-and-vuln-sources, Property 5: Every package is accounted for, and gaps are never clean
// **Validates: Requirements 10.6, 10.8, 10.9**
func TestOutcomeAccountingProperty(t *testing.T) {
	purls := PurlTypesForTest()
	rapid.Check(t, func(t *rapid.T) {
		now := time.Unix(1_700_000_000, 0)
		online := rapid.Bool().Draw(t, "online")
		ecos := rapid.SampledFrom(append(append([]string{}, purls...), "unknowntype", "bogus")).Draw
		names := []string{"a", "b", "c"}
		versions := []string{"1", "2"}

		n := rapid.IntRange(0, 12).Draw(t, "n")
		pkgs := make([]Package, n)
		for i := range pkgs {
			e := ecos(t, fmt.Sprintf("eco%d", i))
			nm := rapid.SampledFrom(names).Draw(t, fmt.Sprintf("name%d", i))
			v := rapid.SampledFrom(versions).Draw(t, fmt.Sprintf("ver%d", i))
			pkgs[i] = Package{Ecosystem: e, Name: nm, Version: v, Purl: "pkg:" + e + "/" + nm + "@" + v}
		}

		f := &p5OSV{modes: map[p5Key]p5Mode{}, advs: map[p5Key][]string{}, queried: map[p5Key]bool{}}
		cache := &p5Cache{rows: map[p5Key]CacheEntry{}}
		type exp struct {
			answered bool
			advs     int
		}
		want := map[Package]exp{}
		for _, p := range pkgs {
			oe, ok := osv.Ecosystem(p.Ecosystem)
			if !ok {
				want[p] = exp{}
				continue
			}
			k := p5Key{oe, p.Name, p.Version}
			if _, seen := f.modes[k]; !seen {
				m := rapid.SampledFrom([]p5Mode{p5Answered, p5Empty, p5Timeout, p5Conn, p5OSVErr}).Draw(t, "mode")
				f.modes[k] = m
				if m == p5Answered {
					na := rapid.IntRange(1, 3).Draw(t, "nadv")
					for j := 0; j < na; j++ {
						f.advs[k] = append(f.advs[k], fmt.Sprintf("ADV-%s-%s-%d", k.name, k.version, j))
					}
				}
				// 0 none, 1 fresh, 2 stale
				switch rapid.IntRange(0, 2).Draw(t, "cache") {
				case 1, 2:
					c := rapid.IntRange(0, 2).Draw(t, "ncached")
					var advs []Advisory
					for j := 0; j < c; j++ {
						advs = append(advs, Advisory{ID: fmt.Sprintf("C-%d", j)})
					}
					raw, _ := json.Marshal(advs)
					age := time.Hour
					if rapid.Bool().Draw(t, "stale") {
						age = 48 * time.Hour
					}
					cache.rows[k] = CacheEntry{Ecosystem: k.eco, Name: k.name, Version: k.version,
						Source: cacheSourceBasic, FetchedAt: now.Add(-age).UnixMilli(), Advisories: raw}
				}
			}
		}
		// Snapshot the pre-Check cache and derive expectations from it.
		pre := map[p5Key]CacheEntry{}
		for k, v := range cache.rows {
			pre[k] = v
		}
		for _, p := range pkgs {
			oe, ok := osv.Ecosystem(p.Ecosystem)
			if !ok {
				continue
			}
			k := p5Key{oe, p.Name, p.Version}
			row, cached := pre[k]
			fresh := cached && now.Sub(time.UnixMilli(row.FetchedAt)) < CacheFreshFor
			var e exp
			cachedAdvs := func() int {
				var a []Advisory
				_ = json.Unmarshal(row.Advisories, &a)
				return len(a)
			}
			switch {
			case fresh:
				e = exp{true, cachedAdvs()}
			case !online:
				if cached {
					e = exp{true, cachedAdvs()}
				}
			default:
				switch f.modes[k] {
				case p5Answered:
					e = exp{true, len(f.advs[k])}
				case p5Empty:
					e = exp{true, 0}
				default:
					if cached {
						e = exp{true, cachedAdvs()}
					}
				}
			}
			want[p] = e
		}

		ck := NewChecker(CheckerDeps{OSV: f, Cache: cache, Now: func() time.Time { return now }, Online: func() bool { return online }})
		out := ck.Check(context.Background(), pkgs)

		count := map[Package]int{}
		for _, p := range pkgs {
			count[p]++
		}
		inF, inC, inG := map[Package]int{}, map[Package]int{}, map[Package]int{}
		for _, fd := range out.Findings {
			inF[fd.Package]++
		}
		for _, c := range out.Clean {
			inC[c]++
		}
		for _, g := range out.Gaps {
			if g.Cause == "" {
				t.Fatalf("gap without cause: %+v", g)
			}
			if g.Package.Name == "" || g.Package.Version == "" || g.Package.Ecosystem == "" {
				t.Fatalf("gap lost package identity: %+v", g)
			}
			inG[g.Package]++
		}
		total := len(out.Clean) + len(out.Gaps)
		seenF := 0
		for p, c := range count {
			cats := 0
			if inF[p] > 0 {
				cats++
				seenF += c
			}
			if inC[p] > 0 {
				cats++
			}
			if inG[p] > 0 {
				cats++
			}
			if cats != 1 {
				t.Fatalf("package %+v in %d categories (F=%d C=%d G=%d)", p, cats, inF[p], inC[p], inG[p])
			}
			w := want[p]
			switch {
			case !w.answered:
				if inG[p] != c {
					t.Fatalf("unanswered %+v: gaps=%d want %d", p, inG[p], c)
				}
			case w.advs == 0:
				if inC[p] != c {
					t.Fatalf("empty %+v: clean=%d want %d", p, inC[p], c)
				}
			default:
				if inF[p] != c*w.advs {
					t.Fatalf("answered %+v: findings=%d want %d", p, inF[p], c*w.advs)
				}
			}
		}
		if total+seenF != len(pkgs) {
			t.Fatalf("accounted %d of %d packages", total+seenF, len(pkgs))
		}
		for _, g := range out.Gaps {
			if _, ok := osv.Ecosystem(g.Package.Ecosystem); !ok && g.Cause != GapUnsupportedEcosys {
				t.Fatalf("unsupported package cause %q", g.Cause)
			}
			if f.queried[p5Key{}] {
				t.Fatal("unexpected query")
			}
		}
	})
}

// PurlTypesForTest returns the supported purl types in a stable order.
func PurlTypesForTest() []string {
	m := osv.PurlTypes()
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
