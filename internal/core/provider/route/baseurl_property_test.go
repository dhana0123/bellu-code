package route_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// Feature: adaptive-model-layer, Property 5: Catalog base URL is where requests go
//
// **Validates: Requirements 2.7**
func TestPropertyCatalogBaseURLIsWhereRequestsGo(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	seg := rapid.StringMatching(`[a-z0-9]{1,8}`)
	rapid.Check(t, func(rt *rapid.T) {
		segs := rapid.SliceOfN(seg, 0, 3).Draw(rt, "segments")
		prefix := ""
		for _, s := range segs {
			prefix += "/" + s
		}
		baseURL := srv.URL + prefix
		if rapid.Bool().Draw(rt, "trailingSlash") {
			baseURL += "/"
		}
		m := catalog.Model{ProviderID: "acme", ID: "m", Route: catalog.RouteFields{
			NPM: "@ai-sdk/openai-compatible", API: baseURL,
		}}
		f := route.Factory(route.Config{
			Lookup: func(_, id string) (catalog.Model, bool) { return m, id == "m" },
			Models: func(string) []catalog.Model { return []catalog.Model{m} },
			Key:    func(string) func() string { return func() string { return "k" } },
		})
		p, ok := f("acme")
		if !ok {
			rt.Fatal("provider missing")
		}
		path = ""
		for _, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
			if err != nil {
				rt.Fatalf("stream: %v (base %q)", err, baseURL)
			}
		}
		want := prefix + "/chat/completions"
		if path != want || !strings.HasSuffix(path, "/chat/completions") {
			rt.Fatalf("base %q: request path %q, want %q", baseURL, path, want)
		}
	})
}
