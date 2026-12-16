package scans_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/api/scans"
	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/server"
	"github.com/dhana0123/bellu-code/internal/server/routes"
)

type stubOrch struct{ scanners.Orchestrator }

// emptyProgress knows no scan.
type emptyProgress struct{}

func (emptyProgress) SubscribeScan(string, uint64) (belluscan.ProgressSnapshot, <-chan belluscan.ProgressItem, func(), bool) {
	return belluscan.ProgressSnapshot{}, nil, func() {}, false
}

func frontDoor(enabled bool) http.Handler {
	d := scans.Deps{Orch: stubOrch{}, Progress: emptyProgress{}}
	return &server.Server{
		Table: routes.MustLoadEmbedded(),
		Auth:  auth.New("pw"),
		Go:    scans.New(d, enabled),
		Proxy: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }),
	}
}

func get(h http.Handler, path string, authed bool, mut func(*http.Request)) int {
	r := httptest.NewRequest("GET", path, nil)
	if authed {
		r.SetBasicAuth("bellucode", "pw")
	}
	if mut != nil {
		mut(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

// Feature: project-scan-dashboard, Property 22: Unknown or unauthenticated stream requests are rejected.
// **Validates: Requirements 7.2, 7.4**
func TestPropertyStreamRejected(t *testing.T) {
	h := frontDoor(true)
	rapid.Check(t, func(rt *rapid.T) {
		id := rapid.StringMatching(`[A-Za-z0-9_.~ %?#&=+:@!$'()*,;"<>\\|^-]{1,40}`).Draw(rt, "id")
		// Real scan ids are "ps_<hex>". "." and ".." are path dot-segments that
		// net/http's ServeMux cleans with a 307 redirect, which is standard Go
		// behavior. Auth runs before the mux, so the 401 checks still apply to
		// them; only the authenticated unknown-scan check excludes them.
		dot := id == "." || id == ".."
		path := scans.Prefix + "/" + url.PathEscape(id) + "/events"
		if c := get(h, path, false, nil); c != http.StatusUnauthorized {
			rt.Fatalf("unauthenticated %q: %d", path, c)
		}
		bad := func(r *http.Request) { r.SetBasicAuth("bellucode", "wrong") }
		if c := get(h, path, false, bad); c != http.StatusUnauthorized {
			rt.Fatalf("wrong credentials %q: %d", path, c)
		}
		if dot {
			return
		}
		if c := get(h, path, true, nil); c != http.StatusNotFound {
			rt.Fatalf("unknown scan %q: %d", path, c)
		}
	})
}

// Requirement 7.3: the stream follows the security_scanners flag.
func TestEventsFlagOffIs404(t *testing.T) {
	if c := get(frontDoor(false), scans.Prefix+"/ps_1/events", true, nil); c != http.StatusNotFound {
		t.Fatalf("flag off: %d", c)
	}
}

// Requirement 7.9: the route is declared as a Go-owned, authenticated stream.
// The scans event stream is served by the core Event_Stream (GET /api/event),
// so the route table declares no dedicated per-scan events route. The scan
// events path resolves to the authenticated /api/* fallback, and the core
// stream is a declared, authenticated, streaming route.
func TestEventsRouteDeclared(t *testing.T) {
	tbl := routes.MustLoadEmbedded()
	rt, ok := tbl.Lookup("GET", scans.Prefix+"/ps_1/events")
	if ok && rt.Pattern == scans.Prefix+"/{id}/events" {
		t.Fatalf("scans events must not have its own route, got %+v", rt)
	}
	if !ok || rt.Pattern != "/api/*" || rt.Public || rt.Stream {
		t.Fatalf("scans events should fall back to the authenticated /api/* route, got %+v (found=%v)", rt, ok)
	}
	ev, ok := tbl.Lookup("GET", "/api/event")
	if !ok {
		t.Fatal("core event stream route not declared")
	}
	if ev.Pattern != "/api/event" || ev.Owner != routes.OwnerGo || ev.Group != "event" || !ev.Stream || ev.Public {
		t.Fatalf("unexpected core event stream route %+v", ev)
	}
}
