package httpapi

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/setup"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

type fakeSetup struct{ err error }

func (f fakeSetup) Status(context.Context) (setup.Status, error)    { return setup.Status{Done: 1}, f.err }
func (f fakeSetup) Finish(context.Context) (setup.Status, error)    { return setup.Status{}, f.err }
func (f fakeSetup) SkipIntel(context.Context) (setup.Status, error) { return setup.Status{}, f.err }
func (f fakeSetup) Dismiss(context.Context) (setup.Status, error)   { return setup.Status{}, f.err }

type fakeGraph struct {
	test    vulnsource.TestResult
	saveErr error
}

func (g fakeGraph) Test(context.Context, string, string) vulnsource.TestResult { return g.test }
func (g fakeGraph) Save(_ context.Context, u, _ string) (vulnsource.State, error) {
	if g.saveErr != nil {
		return vulnsource.State{}, g.saveErr
	}
	return vulnsource.State{Configured: true, URL: u}, nil
}
func (g fakeGraph) Remove(context.Context) (vulnsource.State, error) {
	return vulnsource.State{}, g.saveErr
}
func (g fakeGraph) State(context.Context) vulnsource.State { return vulnsource.State{} }

type fakeGaps struct{ asset string }

func (g *fakeGaps) Gaps(_ context.Context, a string) ([]vulnsource.GapRow, error) {
	g.asset = a
	return []vulnsource.GapRow{{Purl: "pkg:npm/a@1", Name: "a", Cause: "network_unavailable"}}, nil
}

func TestSetupRoutes(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"GET /api/setup/status", "POST /api/setup/finish", "POST /api/setup/intel/skip", "POST /api/setup/dismiss"} {
		m, path, _ := strings.Cut(p, " ")
		if rec := e.do(m, path, ""); rec.Code != 503 {
			t.Fatalf("%s nil: %d", p, rec.Code)
		}
	}
	e.core.d.Setup = fakeSetup{}
	if rec := e.do("GET", "/api/setup/status", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"done":1`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	e.core.d.Setup = fakeSetup{err: setup.ErrNoProvider}
	if rec := e.do("POST", "/api/setup/finish", ""); rec.Code != 409 {
		t.Fatalf("finish: %d", rec.Code)
	}
	e.core.d.Setup = fakeSetup{err: errors.New("disk")}
	if rec := e.do("POST", "/api/setup/dismiss", ""); rec.Code != 500 || !strings.Contains(rec.Body.String(), "storage_failed") {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body)
	}
}

func TestVulnGraphRoutes(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/vuln/graph", ""); rec.Code != 503 {
		t.Fatalf("nil: %d", rec.Code)
	}
	body := `{"url":"https://g.example","key":"sekret-key"}`
	e.core.d.OwnGraph = fakeGraph{test: vulnsource.TestResult{Code: vulnsource.CodeKeyRejected}}
	if rec := e.do("POST", "/api/vuln/graph/test", body); rec.Code != 200 || !strings.Contains(rec.Body.String(), "key_rejected") {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	e.core.d.OwnGraph = fakeGraph{test: vulnsource.TestResult{Code: vulnsource.CodeURLInvalid}}
	if rec := e.do("POST", "/api/vuln/graph/test", body); rec.Code != 400 || !strings.Contains(rec.Body.String(), "url_invalid") {
		t.Fatalf("test invalid: %d %s", rec.Code, rec.Body)
	}
	e.core.d.OwnGraph = fakeGraph{saveErr: &vulnsource.OwnGraphError{Code: vulnsource.CodeTimeout}}
	if rec := e.do("PUT", "/api/vuln/graph", body); rec.Code != 400 || !strings.Contains(rec.Body.String(), "timeout") {
		t.Fatalf("save timeout: %d %s", rec.Code, rec.Body)
	}
	e.core.d.OwnGraph = fakeGraph{saveErr: &vulnsource.OwnGraphError{Code: vulnsource.CodeStorageFailed}}
	if rec := e.do("PUT", "/api/vuln/graph", body); rec.Code != 500 || strings.Contains(rec.Body.String(), "sekret") {
		t.Fatalf("save storage: %d %s", rec.Code, rec.Body)
	}
	e.core.d.OwnGraph = fakeGraph{}
	rec := e.do("PUT", "/api/vuln/graph", body)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "key") || strings.Contains(rec.Body.String(), "sekret") {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("DELETE", "/api/vuln/graph", ""); rec.Code != 200 {
		t.Fatalf("remove: %d", rec.Code)
	}
}

func TestVulnGaps(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/vuln/gaps?asset=x", ""); rec.Code != 503 {
		t.Fatalf("nil: %d", rec.Code)
	}
	g := &fakeGaps{}
	e.core.d.VulnGaps = g
	e.core.d.AssetID = func(root string) (string, error) { return "asset:" + root, nil }
	rec := e.do("GET", "/api/vuln/gaps?root=/p", "")
	if rec.Code != 200 || g.asset != "asset:/p" || !strings.Contains(rec.Body.String(), "network_unavailable") {
		t.Fatalf("root: %d %s %q", rec.Code, rec.Body, g.asset)
	}
	if rec = e.do("GET", "/api/vuln/gaps?asset=a1", ""); rec.Code != 200 || g.asset != "a1" {
		t.Fatalf("asset: %d %q", rec.Code, g.asset)
	}
	if rec = e.do("GET", "/api/vuln/gaps", ""); rec.Code != 400 {
		t.Fatalf("none: %d", rec.Code)
	}
}
