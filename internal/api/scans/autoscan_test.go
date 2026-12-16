package scans

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func wantKeys(t *testing.T, name string, m map[string]any, want ...string) {
	t.Helper()
	sort.Strings(want)
	if got := strings.Join(keysOf(m), ","); got != strings.Join(want, ",") {
		t.Fatalf("%s keys = %s, want %s", name, got, strings.Join(want, ","))
	}
}

func autoScanID(p string) string { return strings.ReplaceAll(url.PathEscape(p), "/", "%2F") }

// Validates: Requirements 2.4, 4.5
func TestAutoScanRealStoreEndToEnd(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := belluscan.OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	const proj = "/work/my proj"
	if r, added, err := store.Add(ctx, proj, belluscan.SourceAPI); err != nil || !added || !r.AutoScan {
		t.Fatalf("add = %+v %v %v, want new root with autoScan on", r, added, err)
	}
	h := rootsHandler(Deps{Roots: store, Projects: &fakeProjects{}})
	id := autoScanID(proj)

	code, out := do(h, "PUT", "/projects/"+id+"/auto-scan", `{"autoScan":false}`)
	if code != 200 || out["path"] != proj || out["autoScan"] != false {
		t.Fatalf("put off = %d %v", code, out)
	}
	if r, ok := store.Get(proj); !ok || r.AutoScan {
		t.Fatalf("store after PUT = %+v %v", r, ok)
	}
	listed := func() any {
		_, l := do(h, "GET", "/projects", "")
		for _, it := range l["items"].([]any) {
			if m := it.(map[string]any); m["path"] == proj {
				return m["autoScan"]
			}
		}
		return "missing"
	}
	if got := listed(); got != false {
		t.Fatalf("GET /projects autoScan = %v, want false", got)
	}

	// A new store over the same database sees the persisted value (restart).
	again, err := belluscan.OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := again.Get(proj); !ok || r.AutoScan {
		t.Fatalf("after reopen = %+v %v, want autoScan off", r, ok)
	}

	if code, out = do(h, "PUT", "/projects/"+id+"/auto-scan", `{"autoScan":true}`); code != 200 || out["autoScan"] != true || listed() != true {
		t.Fatalf("put on = %d %v", code, out)
	}
	if code, _ = do(h, "PUT", "/projects/"+autoScanID("/not/added")+"/auto-scan", `{"autoScan":true}`); code != 404 {
		t.Fatalf("unknown project = %d, want 404", code)
	}
}

// Validates: Requirements 2.4
func TestAutoScanInvalidRequests(t *testing.T) {
	fr := &fakeRoots{roots: map[string]belluscan.Root{"/p": {Path: "/p", AutoScan: true}}}
	h := rootsHandler(Deps{Roots: fr})
	for _, c := range []struct{ name, body string }{
		{"empty body", ``},
		{"string value", `{"autoScan":"yes"}`},
		{"number value", `{"autoScan":1}`},
		{"null value", `{"autoScan":null}`},
		{"array body", `[true]`},
		{"unknown field is rejected", `{"autoScan":false,"extra":1}`},
		{"trailing garbage after valid object is not read", `{"autoScan":false} junk`},
	} {
		t.Run(c.name, func(t *testing.T) {
			fr.roots["/p"] = belluscan.Root{Path: "/p", AutoScan: true}
			code, out := do(h, "PUT", "/projects/%2Fp/auto-scan", c.body)
			if c.name == "trailing garbage after valid object is not read" {
				// Current behavior: the decoder reads one JSON value and stops.
				if code != 200 || out["autoScan"] != false {
					t.Fatalf("= %d %v", code, out)
				}
				return
			}
			if code != 400 {
				t.Fatalf("= %d %v, want 400", code, out)
			}
			if !fr.roots["/p"].AutoScan {
				t.Fatal("rejected request changed the stored value")
			}
		})
	}
	fr.roots["/p"] = belluscan.Root{Path: "/p", AutoScan: true}
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if code, _ := do(h, m, "/projects/%2Fp/auto-scan", `{"autoScan":false}`); code != http.StatusMethodNotAllowed && code != http.StatusNotFound {
			t.Fatalf("%s = %d, want 405 or 404", m, code)
		}
		if !fr.roots["/p"].AutoScan {
			t.Fatalf("%s changed the stored value", m)
		}
	}
}

// Validates: Requirements 4.5, 4.6. The schedule and scan endpoints keep the
// request and response shapes they had before the feature; the feature only
// added percent, autoScan and lastTriggeredAt to the project wire.
func TestExistingScanEndpointShapesUnchanged(t *testing.T) {
	h := newHandler(t, true)
	jobKeys := []string{"id", "kind", "targetType", "targetId", "status", "queuedAt", "created", "updated", "resolved", "scannerVersions"}

	code, job := do(h, "POST", "", `{"kind":"secret","targetType":"repository","targetId":"repo1"}`)
	if code != http.StatusAccepted {
		t.Fatalf("enqueue = %d %v", code, job)
	}
	wantKeys(t, "enqueue", job, jobKeys...)
	id := job["id"].(string)

	code, got := do(h, "GET", "/"+id, "")
	if code != 200 {
		t.Fatalf("get = %d", code)
	}
	wantKeys(t, "get", got, jobKeys...)

	code, list := do(h, "GET", "", "")
	if code != 200 {
		t.Fatalf("list = %d", code)
	}
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("list items = %d", len(items))
	}
	wantKeys(t, "list item", items[0].(map[string]any), jobKeys...)
	for k := range list {
		if k != "items" && k != "nextCursor" && k != "truncated" && k != "total" {
			t.Fatalf("list has unexpected key %q", k)
		}
	}

	code, sched := do(h, "PUT", "/schedules/repo1", `{"kind":"secret","targetType":"repository","intervalSeconds":3600,"enabled":true}`)
	if code != 200 {
		t.Fatalf("schedule = %d %v", code, sched)
	}
	wantKeys(t, "schedule", sched, "kind", "targetType", "targetId", "intervalSeconds", "enabled")

	// The schedule request still rejects fields it did not know before.
	if code, _ := do(h, "PUT", "/schedules/repo1", `{"kind":"secret","targetType":"repository","intervalSeconds":3600,"enabled":true,"autoScan":true}`); code != 400 {
		t.Fatalf("schedule with unknown field = %d, want 400", code)
	}
	if code, _ := do(h, "POST", "", `{"kind":"secret","targetType":"repository","targetId":"repo1","autoScan":true}`); code != 400 {
		t.Fatalf("enqueue with unknown field = %d, want 400", code)
	}
}

// Validates: Requirements 4.5. The project wire only gained percent, autoScan
// and lastTriggeredAt (plus the omitempty assetId for the BOM page); every
// prior key is still present.
func TestProjectWireOnlyAdditive(t *testing.T) {
	fr := &fakeRoots{roots: map[string]belluscan.Root{"/p": {Path: "/p", Source: "user", Status: belluscan.StatusNever}}}
	h := rootsHandler(Deps{Roots: fr, Projects: &fakeProjects{}})
	_, out := do(h, "GET", "/projects", "")
	wantKeys(t, "project", out["items"].([]any)[0].(map[string]any),
		"path", "source", "addedAt", "status", "autoScan", "engines", "severity", "warnings", "assetId")
	wantKeys(t, "page", out, "items", "available")

	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", Prefix+"/projects", nil))
	if r.Code != 200 {
		t.Fatalf("list = %d", r.Code)
	}
}
