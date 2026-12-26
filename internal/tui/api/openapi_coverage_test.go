package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

type openapiDoc struct {
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

func loadOpenAPI(t *testing.T) openapiDoc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d openapiDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// templateOf turns a request path into the segment shape of an openapi path:
// every segment that is not literal in the template becomes "{}".
func shapeOf(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

// experimentalAllowlist names the routes the client calls that api/openapi.json
// does not describe. The Core serves each of them from the package in File and
// the Web_App calls the same path (web/packages/app/src/findings, bom and
// scanners), so the terminal UI reads the same data. An entry is removed once
// the route enters api/openapi.json (TestAllowlistIsCurrent fails first).
var experimentalAllowlist = []struct {
	Route  route
	File   string // Core source that registers the route
	Prefix string // literal path the file must contain
}{
	{rFindings, "internal/api/findings/findings.go", "/api/experimental/findings"},
	{rSBOMList, "internal/api/sbom/sbom.go", "/api/experimental/sbom"},
	{rSBOMAsset, "internal/api/sbom/sbom.go", "/api/experimental/sbom"},
	{rScanners, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanRoots, "internal/api/scans/scans.go", "/api/experimental/scans"},
	// Requirement 21.125 to 21.135 (task 22.10).
	{rFindingStatus, "internal/api/findings/findings.go", "/api/experimental/findings"},
	{rBOMAI, "internal/api/bom/bom.go", "/api/experimental/bom"},
	{rBOMCloud, "internal/api/bom/bom.go", "/api/experimental/bom"},
	{rScanEnqueue, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanProject, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanCancel, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanEvents, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanAuto, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanRootAdd, "internal/api/scans/scans.go", "/api/experimental/scans"},
	{rScanRootDel, "internal/api/scans/scans.go", "/api/experimental/scans"},
}

// Every allowlisted route is still absent from api/openapi.json and still
// registered by the Core.
func TestAllowlistIsCurrent(t *testing.T) {
	doc := loadOpenAPI(t)
	if len(experimentalAllowlist) != len(experimentalRoutes) {
		t.Fatalf("allowlist has %d entries, client declares %d experimental routes", len(experimentalAllowlist), len(experimentalRoutes))
	}
	for _, e := range experimentalAllowlist {
		if _, ok := doc.Paths[e.Route.tmpl]; ok {
			t.Errorf("%s is in api/openapi.json now: remove it from the allowlist", e.Route.tmpl)
		}
		src, err := os.ReadFile(filepath.Join("..", "..", "..", e.File))
		if err != nil {
			t.Errorf("%s: %v", e.File, err)
			continue
		}
		if !strings.Contains(string(src), e.Prefix) {
			t.Errorf("%s does not register %s", e.File, e.Prefix)
		}
	}
}

// Every route the client declares is an operation of api/openapi.json.
func TestRoutesExistInOpenAPI(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, r := range allRoutes {
		ops, ok := doc.Paths[r.tmpl]
		if !ok {
			t.Errorf("%s %s: path is absent from api/openapi.json", r.method, r.tmpl)
			continue
		}
		if _, ok := ops[strings.ToLower(r.method)]; !ok {
			t.Errorf("%s %s: method is absent from api/openapi.json", r.method, r.tmpl)
		}
	}
}

// Every request the client really sends matches an operation of
// api/openapi.json, so a route list that drifts from the methods is caught.
func TestSentRequestsExistInOpenAPI(t *testing.T) {
	doc := loadOpenAPI(t)
	shapes := map[string]map[string]bool{}
	for p, ops := range doc.Paths {
		s := shapeOf(p)
		if shapes[s] == nil {
			shapes[s] = map[string]bool{}
		}
		for m := range ops {
			shapes[s][strings.ToUpper(m)] = true
		}
	}

	// Allowlisted routes match like openapi operations.
	for _, e := range experimentalAllowlist {
		sh := shapeOf(e.Route.tmpl)
		if shapes[sh] == nil {
			shapes[sh] = map[string]bool{}
		}
		shapes[sh][e.Route.method] = true
	}
	var mu sync.Mutex
	type hit struct{ method, path string }
	var hits []hit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, hit{r.Method, r.URL.EscapedPath()})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"items":[],"paths":[],"skills":[],"files":[]}`))
	}))
	defer srv.Close()
	c, err := New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	calls := []func() error{
		func() error { _, e := c.Info(ctx); return e },
		func() error { _, e := c.Sessions(ctx, "p"); return e },
		func() error { _, e := c.AllSessions(ctx); return e },
		func() error { _, e := c.Session(ctx, "s"); return e },
		func() error { _, e := c.CreateSession(ctx, CreateSession{}); return e },
		func() error { _, e := c.Messages(ctx, "s"); return e },
		func() error { return c.Prompt(ctx, "s", wire.PromptRequest{Text: "x"}) },
		func() error { return c.Command(ctx, "s", "n", "a") },
		func() error { return c.Shell(ctx, "s", "ls") },
		func() error { return c.Interrupt(ctx, "s") },
		func() error { _, e := c.Fork(ctx, "s", "m"); return e },
		func() error { _, e := c.Revert(ctx, "s", "m", true); return e },
		func() error { _, e := c.Unrevert(ctx, "s"); return e },
		func() error { return c.Compact(ctx, "s") },
		func() error { _, e := c.Export(ctx, "s"); return e },
		func() error { _, e := c.Rename(ctx, "s", "t"); return e },
		func() error { return c.Delete(ctx, "s") },
		func() error { _, e := c.Diff(ctx, "s", true); return e },
		func() error { _, e := c.Permissions(ctx); return e },
		func() error {
			return c.ReplyPermission(ctx, "s", "r", wire.PermissionReply{Reply: wire.ReplyAllowOnce})
		},
		func() error { _, e := c.Questions(ctx); return e },
		func() error { return c.ReplyQuestion(ctx, "s", "q", [][]string{{"a"}}) },
		func() error { return c.DismissQuestion(ctx, "s", "q", "") },
		func() error { _, e := c.PermissionRules(ctx, "p"); return e },
		func() error { _, e := c.CreateRule(ctx, CreateRule{ProjectID: "p", Tool: "t", Pattern: "*"}); return e },
		func() error { _, e := c.UpdateRule(ctx, "r", UpdateRule{Pattern: "x"}); return e },
		func() error { return c.DeleteRule(ctx, "r") },
		func() error { _, e := c.Providers(ctx); return e },
		func() error { return c.ProviderAuth(ctx, "anthropic", Credential{Type: "api", Key: "k"}) },
		func() error { return c.RemoveProviderAuth(ctx, "anthropic") },
		func() error { _, e := c.ProviderLogin(ctx); return e },
		func() error { _, e := c.PollLogin(ctx); return e },
		func() error { _, e := c.Models(ctx, "p"); return e },
		func() error { _, e := c.DefaultModel(ctx); return e },
		func() error { _, e := c.Agents(ctx); return e },
		func() error { _, e := c.Commands(ctx, "s"); return e },
		func() error { _, e := c.Skills(ctx); return e },
		func() error { _, e := c.MCP(ctx); return e },
		func() error { _, e := c.Config(ctx); return e },
		func() error { _, e := c.PatchConfig(ctx, map[string]any{"username": "u"}); return e },
		func() error { _, e := c.FindFiles(ctx, "s", "q", 10); return e },
		func() error { _, e := c.Upload(ctx, "s", "a.png", "image/png", strings.NewReader("x")); return e },
		func() error { _, e := c.ComposerStatus(ctx, "s"); return e },
		func() error { _, e := c.Projects(ctx); return e },
		func() error { _, e := c.AddProject(ctx, AddProject{Path: "/x"}); return e },
		func() error { return c.RemoveProject(ctx, "p") },
		func() error { _, e := c.Plugins(ctx); return e },
		func() error { _, e := c.UpdateSkill(ctx, "s", true); return e },
		func() error { _, e := c.CreateSkill(ctx, CreateSkill{Name: "s"}); return e },
		func() error { _, e := c.InstallSkill(ctx, InstallSkill{URL: "https://x", Name: "s"}); return e },
		func() error { return c.CreateMCP(ctx, CreateMCP{Name: "m", Server: MCPServer{Type: "local"}}) },
		func() error { return c.MCPConnect(ctx, "m") },
		func() error { return c.MCPDisconnect(ctx, "m") },
		func() error { _, e := c.GraphStatus(ctx); return e },
		func() error { _, e := c.Findings(ctx, FindingsQuery{Severity: "high", Limit: 5}); return e },
		func() error { _, e := c.SBOMAssets(ctx); return e },
		func() error { _, e := c.SBOMPackages(ctx, "a", 10); return e },
		func() error { _, e := c.Scanners(ctx); return e },
		func() error { _, e := c.ScanRoots(ctx); return e },
		func() error { _, e := c.SetFindingStatus(ctx, "f1", "resolved", ""); return e },
		func() error { _, e := c.BOMDoc(ctx, "ai"); return e },
		func() error { _, e := c.BOMDoc(ctx, "cloud"); return e },
		func() error {
			_, e := c.StartScan(ctx, ScanRequest{Kind: "vulnerability", TargetType: "repository", TargetID: "/p"})
			return e
		},
		func() error { _, e := c.StartProjectScan(ctx, "/p", false); return e },
		func() error { _, e := c.CancelScan(ctx, "j1"); return e },
		func() error { _, e := c.ScanEvents(ctx, "ps_1", 0, time.Second); return e },
		func() error { _, e := c.SetAutoScan(ctx, "/p", true); return e },
		func() error { _, e := c.AddScanRoot(ctx, "/p"); return e },
		func() error { return c.RemoveScanRoot(ctx, "/p") },
	}
	for i, call := range calls {
		if err := call(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if len(hits) != len(calls) {
		t.Fatalf("%d requests for %d calls", len(hits), len(calls))
	}
	seen := map[string]bool{}
	for _, h := range hits {
		segs := strings.Split(h.path, "/")
		matched := false
		for s, methods := range shapes {
			ss := strings.Split(s, "/")
			if len(ss) != len(segs) || !methods[h.method] {
				continue
			}
			ok := true
			for i := range ss {
				if ss[i] != "{}" && ss[i] != segs[i] {
					ok = false
					break
				}
			}
			if ok {
				matched = true
				seen[h.method+" "+s] = true
				break
			}
		}
		if !matched {
			t.Errorf("client sent %s %s, which is absent from api/openapi.json", h.method, h.path)
		}
	}
	// Each declared route is exercised by a call above.
	for _, r := range append(append([]route{}, allRoutes...), experimentalRoutes...) {
		if !seen[r.method+" "+shapeOf(r.tmpl)] {
			t.Errorf("route %s %s is declared but no client method sends it", r.method, r.tmpl)
		}
	}
}
