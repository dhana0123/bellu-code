package scans

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

func (f *fakeRoots) SetAutoScan(_ context.Context, p string, on bool) error {
	if f.setErr != nil {
		return f.setErr
	}
	r, ok := f.roots[p]
	if !ok {
		return belluscan.ErrUnknownRoot
	}
	r.AutoScan = on
	f.roots[p] = r
	return nil
}

func TestProjectListSurfacesPercentAutoScanTrigger(t *testing.T) {
	pct, trig := 42, time.Unix(500, 0)
	fr := &fakeRoots{roots: map[string]belluscan.Root{
		"/a": {Path: "/a", AutoScan: true, Percent: &pct, LastTriggeredAt: &trig, Status: belluscan.StatusRunning},
		"/b": {Path: "/b", Status: belluscan.StatusNever},
	}}
	_, out := do(rootsHandler(Deps{Roots: fr, Projects: &fakeProjects{}}), "GET", "/projects", "")
	for _, it := range out["items"].([]any) {
		m := it.(map[string]any)
		switch m["path"] {
		case "/a":
			if m["percent"] != float64(42) || m["autoScan"] != true || m["lastTriggeredAt"] == nil {
				t.Fatalf("/a = %v", m)
			}
		case "/b":
			if _, has := m["percent"]; has || m["autoScan"] != false {
				t.Fatalf("/b = %v", m)
			}
			if _, has := m["lastTriggeredAt"]; has {
				t.Fatalf("/b has lastTriggeredAt: %v", m)
			}
		}
	}
}

func TestAutoScanEndpoint(t *testing.T) {
	fr := &fakeRoots{roots: map[string]belluscan.Root{"/work/my proj": {Path: "/work/my proj", AutoScan: true}}}
	h := rootsHandler(Deps{Roots: fr})
	id := strings.ReplaceAll(url.PathEscape("/work/my proj"), "/", "%2F")
	code, out := do(h, "PUT", "/projects/"+id+"/auto-scan", `{"autoScan":false}`)
	if code != 200 || out["path"] != "/work/my proj" || out["autoScan"] != false || fr.roots["/work/my proj"].AutoScan {
		t.Fatalf("put = %d %v", code, out)
	}
	cases := []struct {
		name, path, body string
		err              error
		code             int
	}{
		{"bad json", id, `nope`, nil, 400},
		{"missing autoScan", id, `{}`, nil, 400},
		{"unknown", "%2Fnope", `{"autoScan":true}`, nil, 404},
		{"store failure", id, `{"autoScan":true}`, errors.New("disk"), 500},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fr.setErr = c.err
			if code, out := do(h, "PUT", "/projects/"+c.path+"/auto-scan", c.body); code != c.code {
				t.Fatalf("code = %d %v, want %d", code, out, c.code)
			}
		})
	}
	off := New(Deps{Orch: noOrch{}, Roots: fr}, false)
	if code, _ := do(off, "PUT", "/projects/"+id+"/auto-scan", `{"autoScan":true}`); code != 404 {
		t.Fatalf("flag off = %d", code)
	}
}
