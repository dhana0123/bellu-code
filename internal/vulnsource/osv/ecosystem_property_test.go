package osv

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"
)

// Feature: onboarding-and-vuln-sources, Property 6: Unsupported ecosystems send nothing
// **Validates: Requirements 10.8**
func TestProperty6_UnsupportedEcosystemsSendNothing(t *testing.T) {
	table := PurlTypes()
	var keys []string
	for k := range table {
		keys = append(keys, k)
	}

	t.Run("outside the table returns false", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			s := rapid.String().Draw(t, "type")
			if _, in := table[strings.ToLower(s)]; in {
				t.Skip()
			}
			if e, ok := Ecosystem(s); ok || e != "" {
				t.Fatalf("Ecosystem(%q) = %q, %v; want \"\", false", s, e, ok)
			}
		})
	})

	t.Run("supported types in any case return the table value", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			k := rapid.SampledFrom(keys).Draw(t, "key")
			var b strings.Builder
			for _, r := range k {
				if rapid.Bool().Draw(t, "upper") {
					b.WriteString(strings.ToUpper(string(r)))
				} else {
					b.WriteRune(r)
				}
			}
			e, ok := Ecosystem(b.String())
			if !ok || e != table[k] {
				t.Fatalf("Ecosystem(%q) = %q, %v; want %q, true", b.String(), e, ok, table[k])
			}
		})
	})

	t.Run("client never sends a query with an empty ecosystem", func(t *testing.T) {
		var hits atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()
		c := New(Options{BaseURL: srv.URL})
		rapid.Check(t, func(t *rapid.T) {
			hits.Store(0)
			qs := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) Query {
				return Query{Name: rapid.String().Draw(t, "name"), Version: rapid.String().Draw(t, "ver")}
			}), 0, 5).Draw(t, "queries")
			res, err := c.QueryBatch(context.Background(), qs)
			if err != nil {
				t.Fatal(err)
			}
			if len(res) != len(qs) {
				t.Fatalf("got %d results for %d queries", len(res), len(qs))
			}
			for i, r := range res {
				if !errors.Is(r.Err, ErrNoEcosystem) || len(r.IDs) != 0 {
					t.Fatalf("result %d = %+v; want ErrNoEcosystem", i, r)
				}
			}
			if n := hits.Load(); n != 0 {
				t.Fatalf("%d requests sent for queries without ecosystem", n)
			}
		})
	})
}
