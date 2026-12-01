package scans

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
)

type fakeRoots struct{ roots map[string]belluscan.Root }

func (f *fakeRoots) List() []belluscan.Root {
	var out []belluscan.Root
	for _, r := range f.roots {
		out = append(out, r)
	}
	return out
}
func (f *fakeRoots) Add(_ context.Context, p, src string) (belluscan.Root, bool, error) {
	if r, ok := f.roots[p]; ok {
		return r, false, nil
	}
	r := belluscan.Root{Path: p, Source: src, AddedAt: time.Unix(1, 0), Status: belluscan.StatusNever}
	f.roots[p] = r
	return r, true, nil
}
func (f *fakeRoots) Remove(_ context.Context, p string) (bool, error) {
	r, ok := f.roots[p]
	if ok && r.Source == belluscan.SourceEnv {
		return false, belluscan.ErrEnvRoot
	}
	delete(f.roots, p)
	return ok, nil
}

type noOrch struct{ scanners.Orchestrator }

func rootsHandler(d Deps) http.Handler {
	d.Orch = noOrch{}
	return New(d, true)
}

func TestRootsListShowsRunSummary(t *testing.T) {
	start, end := time.Unix(100, 0), time.Unix(160, 0)
	rep, _ := json.Marshal(belluscan.RunSummary{ToolVersion: "0.1.0", RulePackVersion: "2025.1.0", DataSource: "osv", UnresolvedPurls: 2,
		Engines:  []belluscan.EngineStatus{{Name: "vuln", Status: "ran", DataSource: "osv", UnresolvedPurls: 2}, {Name: "iac", Status: "skipped", Reason: "no files"}},
		Severity: map[string]int{"high": 3}, Warnings: []string{"egress not enforced"}})
	fr := &fakeRoots{roots: map[string]belluscan.Root{"/p": {Path: "/p", Source: "env", AddedAt: start, Status: belluscan.StatusSucceeded,
		ScanID: "ps_1", StartedAt: &start, EndedAt: &end, Report: rep}, "/q": {Path: "/q", Source: "user", Status: belluscan.StatusFailed, Error: "boom"}}}
	h := rootsHandler(Deps{Roots: fr, Projects: &fakeProjects{}})
	code, out := do(h, "GET", "/projects", "")
	if code != 200 || out["available"] != true {
		t.Fatalf("code %d body %v", code, out)
	}
	items := out["items"].([]any)
	var p map[string]any
	for _, it := range items {
		if m := it.(map[string]any); m["path"] == "/p" {
			p = m
		}
	}
	if p["status"] != "succeeded" || p["toolVersion"] != "0.1.0" || p["rulePackVersion"] != "2025.1.0" || p["dataSource"] != "osv" ||
		p["unresolvedPurls"] != float64(2) || p["severity"].(map[string]any)["high"] != float64(3) ||
		len(p["engines"].([]any)) != 2 || p["warnings"].([]any)[0] != "egress not enforced" || p["endedAt"] == nil {
		t.Fatalf("root %v", p)
	}
	for _, it := range items {
		if m := it.(map[string]any); m["path"] == "/q" && (m["error"] != "boom" || len(m["engines"].([]any)) != 0) {
			t.Fatalf("failed root %v", m)
		}
	}
}

func TestRootsUnavailableWithoutProjects(t *testing.T) {
	_, out := do(rootsHandler(Deps{Roots: &fakeRoots{roots: map[string]belluscan.Root{}}}), "GET", "/projects", "")
	if out["available"] != false || len(out["items"].([]any)) != 0 {
		t.Fatalf("body %v", out)
	}
}

func TestAddAndRemoveRoot(t *testing.T) {
	dir := t.TempDir()
	fr := &fakeRoots{roots: map[string]belluscan.Root{"/env": {Path: "/env", Source: belluscan.SourceEnv}}}
	h := rootsHandler(Deps{Roots: fr, Projects: &fakeProjects{}})
	for _, c := range []struct {
		name, body string
		code       int
	}{
		{"relative", `{"path":"rel"}`, 400}, {"missing", `{}`, 400}, {"etc", `{"path":"/etc"}`, 400},
		{"nonexistent", `{"path":"` + dir + `/nope"}`, 400}, {"ok", `{"path":"` + dir + `"}`, 200}, {"again", `{"path":"` + dir + `"}`, 200},
	} {
		if code, out := do(h, "POST", "/roots", c.body); code != c.code {
			t.Fatalf("%s: code %d %v", c.name, code, out)
		}
	}
	if len(fr.roots) != 2 {
		t.Fatalf("roots %v", fr.roots)
	}
	var added string
	for p, r := range fr.roots {
		if r.Source == belluscan.SourceUser {
			added = p
		}
	}
	if added == "" {
		t.Fatalf("no user root in %v", fr.roots)
	}
	for _, c := range []struct {
		path string
		code int
	}{{"", 400}, {"/unknown", 404}, {"/env", 409}, {added, 200}} {
		r := httptest.NewRequest("DELETE", Prefix+"/roots?path="+c.path, strings.NewReader(""))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.code {
			t.Fatalf("delete %q: %d %s", c.path, w.Code, w.Body.String())
		}
	}
	if _, ok := fr.roots[added]; ok {
		t.Fatal("root not removed")
	}
}

func TestRootRoutesFlagOffAndNotWired(t *testing.T) {
	off := New(Deps{Orch: noOrch{}, Roots: &fakeRoots{roots: map[string]belluscan.Root{}}}, false)
	if code, _ := do(off, "GET", "/projects", ""); code != 404 {
		t.Fatalf("flag off: %d", code)
	}
	on := rootsHandler(Deps{})
	if code, _ := do(on, "POST", "/roots", `{"path":"/tmp"}`); code != 409 {
		t.Fatalf("not wired add: %d", code)
	}
}

func TestCodeStatusSendsBothNames(t *testing.T) {
	h := rootsHandler(Deps{CodeOn: true, CodeStatus: func(context.Context) (CodeStatus, bool) {
		return CodeStatus{BinaryFound: true, Version: "1.2"}, true
	}})
	_, out := do(h, "GET", "/scanners", "")
	cs := out["codeScanner"].(map[string]any)
	if cs["scannerBinaryFound"] != true || cs["scannerVersion"] != "1.2" || cs["foxguardBinaryFound"] != true || cs["foxguardVersion"] != "1.2" {
		t.Fatalf("codeScanner %v", cs)
	}
}
