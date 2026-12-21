package vulnsource

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"pgregory.net/rapid"
)

// p2State is the mutable world the resolver and the Own_Graph stores share.
type p2State struct {
	intel bool
	url   string
	key   string
}

type p2Keys struct{ s *p2State }

func (k p2Keys) Get(context.Context) (config.Secret, bool, error) {
	return config.Secret(k.s.key), k.s.key != "", nil
}
func (k p2Keys) Put(_ context.Context, v config.Secret) error { k.s.key = v.Reveal(); return nil }
func (k p2Keys) Delete(context.Context) error                 { k.s.key = ""; return nil }

type p2URLs struct{ s *p2State }

func (u p2URLs) Get(context.Context) (string, bool, error) { return u.s.url, u.s.url != "", nil }
func (u p2URLs) Set(_ context.Context, v string) error     { u.s.url = v; return nil }
func (u p2URLs) Clear(context.Context) error               { u.s.url = ""; return nil }

func TestProperty2SourceFollowsStateChanges(t *testing.T) {
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := NewCache(db)
	for i := 0; i < 5; i++ {
		for _, src := range []string{"basic", "hosted", "self_hosted"} {
			if err := cache.Upsert(ctx, CacheEntry{Ecosystem: "npm", Name: fmt.Sprintf("pkg%d", i), Version: "1.0.0",
				Source: src, FetchedAt: int64(1000 + i), Advisories: []byte(`["GHSA-x"]`)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	dump := func() [][]any {
		rows, err := db.QueryContext(ctx, `SELECT ecosystem, name, version, source, fetched_at, advisories FROM vuln_lookup_cache ORDER BY ecosystem, name, version, source`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out [][]any
		for rows.Next() {
			var e, n, v, s, a string
			var f int64
			if err := rows.Scan(&e, &n, &v, &s, &f, &a); err != nil {
				t.Fatal(err)
			}
			out = append(out, []any{e, n, v, s, f, a})
		}
		return out
	}
	seeded := dump()
	if len(seeded) != 15 {
		t.Fatalf("seed rows = %d", len(seeded))
	}

	// Feature: onboarding-and-vuln-sources, Property 2: Source follows state changes
	// Validates: Requirements 8.5, 9.6
	rapid.Check(t, func(rt *rapid.T) {
		st := &p2State{}
		r := &Resolver{
			IntelValid: func() bool { return st.intel },
			GraphURL:   func() string { return st.url },
			GraphKey:   func() string { return st.key },
		}
		og := NewOwnGraph(p2Keys{st}, p2URLs{st}, func(context.Context, string, config.Secret) TestResult {
			return TestResult{OK: true}
		})
		steps := rapid.SliceOfN(rapid.IntRange(0, 3), 0, 30).Draw(rt, "steps")
		for i, s := range steps {
			switch s {
			case 0:
				st.intel = true
			case 1:
				st.intel = false
			case 2:
				u := "https://" + rapid.StringMatching(`[a-z]{1,10}\.example\.com`).Draw(rt, "url")
				k := rapid.StringMatching(`[A-Za-z0-9]{1,20}`).Draw(rt, "key")
				if _, err := og.Save(ctx, u, k); err != nil {
					rt.Fatalf("step %d save: %v", i, err)
				}
			case 3:
				if _, err := og.Remove(ctx); err != nil {
					rt.Fatalf("step %d remove: %v", i, err)
				}
			}
			want := Resolve(Inputs{IntelValid: st.intel, GraphURL: st.url, GraphKey: st.key != ""})
			if got := r.Active(ctx); got.Kind != want || got.Label != want.Label() {
				rt.Fatalf("step %d (%d): active %v, want %v (state %+v)", i, s, got, want, *st)
			}
			if got := dump(); !reflect.DeepEqual(got, seeded) {
				rt.Fatalf("step %d (%d): cache changed: %d rows", i, s, len(got))
			}
		}
	})
}
