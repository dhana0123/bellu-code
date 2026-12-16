package webui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/server"
)

// Property 28: Static fallback.
// For any GET path outside the API prefixes, the handler returns the embedded
// file when one exists at that path and index.html otherwise. API paths are
// never answered by the static handler.
//
// **Validates: Requirements 12.4**

const fallbackIndex = "<html><body>INDEX</body></html>"

var fallbackFiles = map[string]string{
	"index.html":        fallbackIndex,
	"favicon.svg":       "<svg/>",
	"docs/guide.html":   "<html>guide</html>",
	"_assets/app-1.js":  "console.log(1)",
	"sessions/data.txt": "data",
}

func fallbackHandler(t *rapid.T) http.Handler {
	fsys := fstest.MapFS{}
	for k, v := range fallbackFiles {
		fsys[k] = &fstest.MapFile{Data: []byte(v)}
	}
	h, err := New(Options{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func genSegment() *rapid.Generator[string] {
	return rapid.StringMatching(`[a-z0-9_-]{1,8}`)
}

// genPath builds non-API paths: either a known file or a random SPA route.
func genPath() *rapid.Generator[string] {
	known := rapid.SampledFrom([]string{
		"/", "/index.html", "/favicon.svg", "/docs/guide.html", "/_assets/app-1.js", "/sessions/data.txt",
	})
	random := rapid.Map(rapid.SliceOfN(genSegment(), 1, 4), func(s []string) string {
		return "/" + strings.Join(s, "/")
	})
	return rapid.OneOf(known, random)
}

func TestPropertyStaticFallback(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		h := fallbackHandler(t)
		p := genPath().Draw(t, "path")
		if server.IsAPIPath(p) {
			t.Skip()
		}
		w := do(h, http.MethodGet, p)
		key := strings.TrimPrefix(p, "/")
		want, ok := fallbackFiles[key]
		if !ok {
			if strings.HasPrefix(key, "_assets/") || strings.HasPrefix(key, "icons/") {
				if w.Code != http.StatusNotFound {
					t.Fatalf("%s: missing asset must 404, got %d", p, w.Code)
				}
				return
			}
			want = fallbackIndex
		}
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", p, w.Code)
		}
		got, _ := io.ReadAll(w.Body)
		if string(got) != want {
			t.Fatalf("%s: body %q, want %q", p, got, want)
		}
	})
}

// With no index.html the fallback is a 404 app_build_missing JSON error.
func TestPropertyStaticFallbackEmptyBuild(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		h, err := New(Options{FS: fstest.MapFS{}})
		if err != nil {
			t.Fatal(err)
		}
		p := "/" + strings.Join(rapid.SliceOfN(genSegment(), 0, 3).Draw(t, "segs"), "/")
		if server.IsAPIPath(p) || strings.HasPrefix(p, "/_assets/") || strings.HasPrefix(p, "/icons/") {
			t.Skip()
		}
		w := do(h, http.MethodGet, p)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "app_build_missing") {
			t.Fatalf("%s: got %d %s", p, w.Code, w.Body.String())
		}
	})
}

// Every path under an API prefix is classified as API, so the server never
// hands it to the static handler.
func TestPropertyAPIPathsNeverStatic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pre := rapid.SampledFrom([]string{"/api", "/auth"}).Draw(t, "prefix")
		rest := strings.Join(rapid.SliceOfN(genSegment(), 0, 3).Draw(t, "rest"), "/")
		if rest != "" {
			rest = "/" + rest
		}
		if !server.IsAPIPath(pre + rest) {
			t.Fatalf("%q not classified as API", pre+rest)
		}
	})
	if !server.IsAPIPath("/openapi.json") {
		t.Fatal("/openapi.json must be an API path")
	}
}
