package routes_test

import (
	"net/http"
	"sort"
	"testing"

	apifindings "github.com/dhana0123/bellu-code/internal/api/findings"
	apiscans "github.com/dhana0123/bellu-code/internal/api/scans"
	"github.com/dhana0123/bellu-code/internal/server/routes"
)

// recorder implements the Registrar interface of the api packages and keeps
// every pattern passed to HandleFunc.
type recorder struct{ patterns []string }

func (r *recorder) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
}

// mounted lists each mount function under test.
// internal/api/findings exposes it.
var mounted = map[string]func(r *recorder){
	"scans.Mount":          func(r *recorder) { apiscans.Mount(r, apiscans.Deps{}, false) },
	"findings.Mount":       func(r *recorder) { apifindings.Mount(r, nil, false) },
	"findings.MountSource": func(r *recorder) { apifindings.MountSource(r, nil, nil, false) },
}

// TestMountedRoutesAreListed fails when a route registered by an api package
// has no routes.yaml entry, because an unlisted /api path is non-public.
func TestMountedRoutesAreListed(t *testing.T) {
	list, err := routes.Parse(routes.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, r := range list {
		listed[r.Method+" "+r.Pattern] = true
	}
	names := make([]string, 0, len(mounted))
	for n := range mounted {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		rec := &recorder{}
		mounted[name](rec)
		if len(rec.patterns) == 0 {
			t.Errorf("%s registered no routes", name)
		}
		for _, p := range rec.patterns {
			if !listed[p] {
				t.Errorf("%s registers %q, which has no entry in routes.yaml", name, p)
			}
		}
	}
}
