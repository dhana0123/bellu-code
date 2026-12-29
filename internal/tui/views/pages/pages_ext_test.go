package pages_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// extFake adds the Core calls of task 22.10 to fake.
type extFake struct {
	*fake
	queries   []api.FindingsQuery
	pages     map[string]api.FindingsPage // by cursor; "" is the first page
	statusErr error
	statusTo  string // the status the Core answers with; empty echoes the request
	bom       map[string]api.BOMDocument
	bomErr    map[string]error
	plugins   []api.PluginStatus
	scanSeq   int
	events    []api.ScanProgress
	skillText string
	skillRO   bool
	writeErr  error
	written   string
	authURL   string
	authAfter int // reads of MCP after which the server is signed in
	mcpReads  int
}

func newExt() *extFake {
	return &extFake{fake: newFake(), bom: map[string]api.BOMDocument{}, bomErr: map[string]error{}}
}

func (f *extFake) Findings(_ context.Context, q api.FindingsQuery) (api.FindingsPage, error) {
	if err := f.rec("Findings"); err != nil {
		return api.FindingsPage{}, err
	}
	f.queries = append(f.queries, q)
	if f.pages != nil {
		return f.pages[q.Cursor], nil
	}
	return api.FindingsPage{Items: f.findings}, nil
}

func (f *extFake) SetFindingStatus(_ context.Context, id, status, _ string) (api.Finding, error) {
	if err := f.rec("SetFindingStatus " + id + " " + status); err != nil {
		return api.Finding{}, err
	}
	if f.statusErr != nil {
		return api.Finding{}, f.statusErr
	}
	if f.statusTo != "" {
		status = f.statusTo
	}
	return api.Finding{ID: id, Status: status}, nil
}

func (f *extFake) BOMDoc(_ context.Context, kind string) (api.BOMDocument, error) {
	if err := f.rec("BOMDoc " + kind); err != nil {
		return api.BOMDocument{}, err
	}
	if err := f.bomErr[kind]; err != nil {
		return api.BOMDocument{}, err
	}
	return f.bom[kind], nil
}

func (f *extFake) StartScan(_ context.Context, in api.ScanRequest) (api.ScanJob, error) {
	if err := f.rec("StartScan " + in.Kind + " " + in.TargetID); err != nil {
		return api.ScanJob{}, err
	}
	return api.ScanJob{ID: "job1", Kind: in.Kind, Status: "queued", TargetID: in.TargetID}, nil
}

func (f *extFake) StartProjectScan(_ context.Context, dir string, force bool, _ ...string) (api.ProjectScan, error) {
	if err := f.rec("StartProjectScan " + dir + " " + strconv.FormatBool(force)); err != nil {
		return api.ProjectScan{}, err
	}
	return api.ProjectScan{ScanID: "ps_1", Directory: dir}, nil
}

func (f *extFake) CancelScan(_ context.Context, id string) (api.ScanJob, error) {
	if err := f.rec("CancelScan " + id); err != nil {
		return api.ScanJob{}, err
	}
	return api.ScanJob{ID: id, Status: "cancelled"}, nil
}

func (f *extFake) ScanEvents(_ context.Context, id string, after uint64, _ time.Duration) (api.ScanProgress, error) {
	if err := f.rec("ScanEvents " + id + " " + strconv.FormatUint(after, 10)); err != nil {
		return api.ScanProgress{}, err
	}
	if f.scanSeq >= len(f.events) {
		return api.ScanProgress{Percent: 100, Done: true, Status: "succeeded", LastSeq: after}, nil
	}
	p := f.events[f.scanSeq]
	f.scanSeq++
	return p, nil
}

func (f *extFake) SetAutoScan(_ context.Context, path string, on bool) (api.ScanRoot, error) {
	if err := f.rec("SetAutoScan " + path + " " + strconv.FormatBool(on)); err != nil {
		return api.ScanRoot{}, err
	}
	for i := range f.roots.Items {
		if f.roots.Items[i].Path == path {
			f.roots.Items[i].AutoScan = on
			return f.roots.Items[i], nil
		}
	}
	return api.ScanRoot{}, errors.New("unknown root")
}

func (f *extFake) AddScanRoot(_ context.Context, path string) (api.ScanRoot, error) {
	if err := f.rec("AddScanRoot " + path); err != nil {
		return api.ScanRoot{}, err
	}
	r := api.ScanRoot{Path: path, Status: "idle"}
	f.roots.Items = append(f.roots.Items, r)
	return r, nil
}

func (f *extFake) RemoveScanRoot(_ context.Context, path string) error {
	if err := f.rec("RemoveScanRoot " + path); err != nil {
		return err
	}
	var keep []api.ScanRoot
	for _, r := range f.roots.Items {
		if r.Path != path {
			keep = append(keep, r)
		}
	}
	f.roots.Items = keep
	return nil
}

func (f *extFake) Plugins(context.Context) ([]api.PluginStatus, error) {
	if err := f.rec("Plugins"); err != nil {
		return nil, err
	}
	return append([]api.PluginStatus(nil), f.plugins...), nil
}

func (f *extFake) MCP(ctx context.Context) ([]api.MCPStatus, error) {
	list, err := f.fake.MCP(ctx)
	if err != nil {
		return nil, err
	}
	f.mcpReads++
	for i := range list {
		if list[i].Auth == "required" && f.authAfter > 0 && f.mcpReads > f.authAfter {
			list[i].Auth = "authorized"
		}
	}
	return list, nil
}

func (f *extFake) MCPAuth(_ context.Context, name string) (api.MCPAuthStart, error) {
	if err := f.rec("MCPAuth " + name); err != nil {
		return api.MCPAuthStart{}, err
	}
	return api.MCPAuthStart{URL: f.authURL}, nil
}

func (f *extFake) SkillFile(_ context.Context, name string) (api.SkillFile, error) {
	if err := f.rec("SkillFile " + name); err != nil {
		return api.SkillFile{}, err
	}
	return api.SkillFile{Path: "/s/" + name + "/SKILL.md", Text: f.skillText, Editable: !f.skillRO}, nil
}

func (f *extFake) WriteSkillFile(_ context.Context, name, text string) (api.SkillInfo, error) {
	if err := f.rec("WriteSkillFile " + name); err != nil {
		return api.SkillInfo{}, err
	}
	if f.writeErr != nil {
		err := f.writeErr
		f.writeErr = nil
		return api.SkillInfo{}, err
	}
	f.written = text
	return api.SkillInfo{Name: name}, nil
}

func (f *extFake) SetupStatus(context.Context) (api.SetupStatus, error) {
	return api.SetupStatus{}, nil
}
func (f *extFake) Sessions(context.Context, string) ([]wire.SessionInfo, error) {
	return nil, nil
}
func (f *extFake) CreateSession(context.Context, api.CreateSession) (wire.SessionInfo, error) {
	return wire.SessionInfo{}, nil
}

var _ app.PageExtAPI = (*extFake)(nil)

func rigExt(t *testing.T, f *extFake, edit func(string) (string, error)) *app.Headless {
	t.Helper()
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	app.RegisterPageEffects(runner, f)
	reg := app.NewRegistry()
	pages.Register(reg, pages.Options{})
	reg.Dialog(app.DialogProvider, func(app.Env, store.DialogState) *app.DialogEntry { return nil })
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }, Editor: edit,
		Getenv: func(k string) string {
			if k == "EDITOR" {
				return "ed"
			}
			return ""
		}}, 120, 36)
}

func lastQuery(f *extFake) api.FindingsQuery { return f.queries[len(f.queries)-1] }

func sampleFindings() []api.Finding {
	return []api.Finding{
		{ID: "1", Title: "SQL injection", Severity: "critical", Status: "open", File: "db.go", StartLine: 7},
		{ID: "2", Title: "Weak hash", Severity: "medium", Status: "in_progress", AssetID: "repo"},
		{ID: "3", Title: "Banner", Severity: "low", Status: "resolved", AssetID: "repo"},
	}
}

// ---- findings (Requirements 21.125 to 21.129) ----

func TestFindingsAskWithLimit500AndSortThenFilterByCore(t *testing.T) {
	f := newExt()
	f.findings = sampleFindings()
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	if q := lastQuery(f); q.Limit != 500 || q.Sort != "-last_seen" || q.Severity != "" {
		t.Fatalf("first query %+v", q)
	}
	key(h, "s")
	if q := lastQuery(f); q.Severity != "critical" || q.Limit != 500 {
		t.Fatalf("severity query %+v", q)
	}
	want(t, h, "severity: critical")
	// The status filter through the filter menu.
	key(h, "f")
	typeText(h, "Status")
	key(h, "enter")
	typeText(h, "Resolved")
	key(h, "enter")
	if q := lastQuery(f); q.Status != "resolved" || q.Severity != "critical" {
		t.Fatalf("status query %+v", q)
	}
	// A text filter is applied to the loaded rows and is not sent.
	n := len(f.queries)
	key(h, "c")
	key(h, "/")
	typeText(h, "weak")
	key(h, "enter")
	if len(f.queries) != n+1 { // clear sent one load; the search did not
		t.Fatalf("%d queries, want %d", len(f.queries), n+1)
	}
	want(t, h, "Weak hash")
	notWant(t, h, "SQL injection", "Banner")
}

func TestFindingsGroupByStatusThenSeverityThenNone(t *testing.T) {
	f := newExt()
	f.findings = sampleFindings()
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	s := screen(h)
	ip, op, rs := strings.Index(s, "In progress 1"), strings.Index(s, "Open 1"), strings.Index(s, "Resolved 1")
	if ip < 0 || op < ip || rs < op {
		t.Fatalf("status groups are not in work order:\n%s", s)
	}
	key(h, "g")
	want(t, h, "Critical 1", "Medium 1", "Low 1", "group: severity")
	key(h, "g")
	want(t, h, "group: none")
	notWant(t, h, "Critical 1", "Open 1")
}

func TestFindingsStatusChangeShowsTheCoreStatus(t *testing.T) {
	f := newExt()
	f.findings = sampleFindings()
	f.statusTo = "completed"
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	// The first group is "In progress"; its row is the first selectable one.
	key(h, "t")
	typeText(h, "Resolved")
	key(h, "enter")
	if f.called("SetFindingStatus 2 resolved") != 1 {
		t.Fatal(f.calls)
	}
	want(t, h, "Weak hash", "Completed 1") // the status the Core returned, not the one asked for
}

func TestFindingsStatusFailureShowsToastAndKeepsStatus(t *testing.T) {
	f := newExt()
	f.findings = sampleFindings()
	f.statusErr = &api.APIError{Status: 409, Message: "status is locked", Method: "POST", Path: "/api/experimental/findings/{id}/status"}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	key(h, "t")
	typeText(h, "Ignored")
	key(h, "enter")
	typeText(h, "test fixture") // the reason the Core asks for
	key(h, "enter")
	want(t, h, "status is locked", "POST /api/experimental/findings/{id}/status 409", "In progress 1")
	if toasts := h.State().Toasts; len(toasts) == 0 || toasts[len(toasts)-1].Level != store.ToastError {
		t.Fatalf("toasts %+v", toasts)
	}
	notWant(t, h, "(saving...)")
}

func TestFindingsLoadMoreAppendsAndKeepsSelection(t *testing.T) {
	f := newExt()
	f.pages = map[string]api.FindingsPage{
		"":   {Items: []api.Finding{{ID: "a", Title: "First", Severity: "high", Status: "open"}}, NextCursor: "c1"},
		"c1": {Items: []api.Finding{{ID: "b", Title: "Second", Severity: "low", Status: "open"}}},
	}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	want(t, h, "First", "Load more")
	notWant(t, h, "Second")
	key(h, "down") // the Load more row
	key(h, "enter")
	if q := lastQuery(f); q.Cursor != "c1" {
		t.Fatalf("query %+v", q)
	}
	want(t, h, "First", "Second")
	notWant(t, h, "Load more")
}

func TestFindingsFailureNamesTheRequest(t *testing.T) {
	f := newExt()
	f.fail["Findings"] = &api.APIError{Status: 500, Message: "boom", Method: "GET", Path: "/api/experimental/findings"}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoFindings)
	want(t, h, "Could not load Security Findings: boom", "r to retry", "Failed request: GET /api/experimental/findings 500")
}

// ---- BOM (Requirements 21.130 to 21.132) ----

func TestBOMTabsLoadWhenFirstShown(t *testing.T) {
	f := newExt()
	f.bom["ai"] = api.BOMDocument{Kind: "ai",
		Components: []api.BOMComponent{{Type: "model", Name: "gpt-x", Version: "1", Licenses: []string{"MIT"}, Locations: []string{"app.py"}}, {Type: "dataset", Name: "wiki"}},
		Findings:   []api.BOMFinding{{Rule: "ai-1", Severity: "high", Component: "gpt-x", Version: "1", Message: "unpinned model"}}}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoBOM)
	want(t, h, "[SBOM]", "AI-BOM", "Cloud-BOM")
	if f.called("BOMDoc") != 0 {
		t.Fatal("a tab was loaded before it was shown")
	}
	key(h, "right")
	if f.called("BOMDoc ai") != 1 {
		t.Fatal(f.calls)
	}
	want(t, h, "▎AI-BOM", "gpt-x", "wiki")
	// The selected component shows its details and the findings that name it.
	key(h, "down") // groups are sorted: dataset, then model
	want(t, h, "Type          model", "[MIT]", "app.py", "HIGH  ai-1  unpinned model")
	key(h, "up")
	want(t, h, "Type          dataset", "No findings for this component.")
	key(h, "left")
	key(h, "right")
	if f.called("BOMDoc ai") != 1 {
		t.Fatal("a tab was loaded twice")
	}
	key(h, "/")
	typeText(h, "wiki")
	key(h, "enter")
	want(t, h, "⌕ wiki", "wiki")
	notWant(t, h, "gpt-x")
}

func TestBOMTabNotEnabledKeepsOtherTabs(t *testing.T) {
	f := newExt()
	f.bomErr["ai"] = &api.APIError{Status: 404, Message: "ai bom is not enabled"}
	f.bom["cloud"] = api.BOMDocument{Components: []api.BOMComponent{{Type: "bucket", Name: "logs"}}}
	f.assets = []api.SBOMAsset{{AssetID: "repo-1", PackageCount: 1}}
	f.packages = []api.SBOMPackage{{Name: "left-pad", Version: "1.3.0"}}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoBOM)
	key(h, "right")
	want(t, h, "AI-BOM is not enabled")
	key(h, "right")
	want(t, h, "▎Cloud-BOM", "logs")
	notWant(t, h, "is not enabled")
	key(h, "right")
	want(t, h, "▎SBOM", "left-pad", "1.3.0")
}

// ---- scanners (Requirements 21.133 to 21.136) ----

func scannerFake() *extFake {
	f := newExt()
	f.roots = api.ScanRootPage{Available: true, Items: []api.ScanRoot{{Path: "/work/alpha", Status: "idle"}}}
	f.scanners = api.ScannerPage{Items: []api.Scanner{{Name: "bellu-scan", Kind: "vulnerability", Version: "1.0"}}}
	return f
}

func TestScannerProjectScanShowsProgressUntilDone(t *testing.T) {
	f := scannerFake()
	f.events = []api.ScanProgress{{Percent: 40, Events: []api.ScanEvent{{Seq: 1, Kind: "engine", Engine: "sast", Status: "started"}}, LastSeq: 1}}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoScanners)
	key(h, "s") // the project row is first
	if f.called("StartProjectScan /work/alpha false") != 1 {
		t.Fatal(f.calls)
	}
	if f.called("ScanEvents ps_1 0") != 1 || f.called("ScanEvents ps_1 1") != 1 {
		t.Fatalf("the stream was not followed with the last sequence: %v", f.calls)
	}
	want(t, h, "Scan succeeded: /work/alpha")
}

func TestScannerJobCancelAutoScanAndRoots(t *testing.T) {
	f := scannerFake()
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoScanners)
	// The page lists the projects only; the selection is on the project.
	key(h, "a")
	want(t, h, "alpha", "Idle", "● Auto")
	key(h, "a")
	notWant(t, h, "● Auto")
	if f.called("SetAutoScan /work/alpha true") != 1 || f.called("SetAutoScan /work/alpha false") != 1 {
		t.Fatal(f.calls)
	}
	key(h, "n")
	typeText(h, "/work/beta")
	key(h, "enter")
	want(t, h, "beta")
	key(h, "d") // remove the selected root
	key(h, "y")
	if f.called("RemoveScanRoot") != 1 {
		t.Fatal(f.calls)
	}
}

func TestScannerFailureNamesPageAndRequestAndKeepsData(t *testing.T) {
	f := scannerFake()
	f.fail["StartProjectScan /work/alpha false"] = &api.APIError{Status: 409, Message: "queue is full", Method: "POST", Path: "/api/experimental/scans/projects"}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoScanners)
	key(h, "s")
	want(t, h, "Security Scanners: Scan failed (POST /api/experimental/scans/projects 409): queue is full", "Press r to retry", "/work/alpha")
}

// ---- customize (Requirements 21.138 to 21.142) ----

func TestCustomizeTabsAreInWebOrderAndAllShowsScopes(t *testing.T) {
	f := newExt()
	f.skills = []api.SkillInfo{{Name: "review", Source: "project", Enabled: true}}
	f.plugins = []api.PluginStatus{{Name: "fmt", Status: "running", Hooks: []string{"tool.after"}}}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoCustomize)
	s := screen(h)
	last := -1
	for _, l := range []string{"All", "Plugins", "MCPs", "Skills", "Subagents", "Rules", "Commands", "Hooks"} {
		i := strings.Index(s, l)
		if i < last {
			t.Fatalf("tab %s is out of order:\n%s", l, s)
		}
		last = i
	}
	want(t, h, "Plugins  1", "fmt", "Configured", "Skills  1", "Project", "Hooks  1", "tool.after")
}

func TestCustomizePluginsToggleWritesConfig(t *testing.T) {
	f := newExt()
	f.plugins = []api.PluginStatus{{Name: "fmt", Status: "running"}}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoCustomize)
	tabs(h, 1)
	wantTab(t, h, "Plugins")
	want(t, h, "■ fmt")
	key(h, "space")
	if f.called("PatchConfig") != 1 {
		t.Fatal(f.calls)
	}
	plugins, _ := f.cfg["plugins"].(map[string]any)
	fmtCfg, _ := plugins["fmt"].(map[string]any)
	if fmtCfg["enabled"] != false {
		t.Fatalf("config %v", f.cfg)
	}
}

func TestCustomizeRulesAndHooksTabs(t *testing.T) {
	f := newExt()
	f.cfg["instructions"] = []string{"docs/STYLE.md", ".bellu/rules.md"}
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoCustomize)
	tabs(h, 5)
	wantTab(t, h, "Rules")
	want(t, h, "docs/STYLE.md", ".bellu/rules.md", pages.AgentsMDLine)
	tabs(h, 2)
	wantTab(t, h, "Hooks")
	want(t, h, pages.NoHooksText)
	f.plugins = []api.PluginStatus{{Name: "fmt", Status: "running", Hooks: []string{"tool.after", "session.start"}}}
	key(h, "r")
	want(t, h, "tool.after", "session.start", "From plugin fmt")
	notWant(t, h, pages.NoHooksText)
}

func TestCustomizeMCPSignInShowsURLAndRefreshes(t *testing.T) {
	f := newExt()
	f.mcp = []api.MCPStatus{{Name: "docs", Status: "failed", Auth: "required"}}
	f.authURL = "https://auth.example/authorize?x=1"
	f.authAfter = 1
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoCustomize)
	tabs(h, 2)
	wantTab(t, h, "MCPs")
	want(t, h, "sign-in needed")
	key(h, "l")
	if f.called("MCPAuth docs") != 1 {
		t.Fatal(f.calls)
	}
	want(t, h, "https://auth.example/authorize?x=1")
	key(h, "enter") // close the dialog
	want(t, h, "Signed in to docs")
	notWant(t, h, "sign-in needed")
}

func TestCustomizeSkillEditOpensEditorAndWrites(t *testing.T) {
	f := newExt()
	f.skills = []api.SkillInfo{{Name: "review", Source: "global", Enabled: true}}
	f.skillText = "---\nname: review\n---\nold"
	var seen []string
	h := rigExt(t, f, func(text string) (string, error) {
		seen = append(seen, text)
		return text + "\nmore", nil
	})
	goTo(h, keys.ActGoCustomize)
	tabs(h, 3)
	key(h, "e")
	if len(seen) != 1 || seen[0] != f.skillText {
		t.Fatalf("the editor saw %q", seen)
	}
	if f.written != f.skillText+"\nmore" {
		t.Fatalf("written %q", f.written)
	}
	want(t, h, "Saved the skill file")
}

func TestCustomizeSkillEditKeepsTheFileWhenTheWriteFails(t *testing.T) {
	f := newExt()
	f.skills = []api.SkillInfo{{Name: "review", Source: "global", Enabled: true}}
	f.skillText = "old"
	f.writeErr = &api.APIError{Status: 400, Message: "front matter is missing", Method: "PUT", Path: "/api/skill/{name}/file"}
	var seen []string
	h := rigExt(t, f, func(text string) (string, error) {
		seen = append(seen, text)
		if len(seen) == 1 {
			return "edited", nil
		}
		return text, nil // the second edit changes nothing
	})
	goTo(h, keys.ActGoCustomize)
	tabs(h, 3)
	key(h, "e")
	want(t, h, "front matter is missing", "PUT /api/skill/{name}/file 400", "The edited file is kept")
	key(h, "e") // opens the editor on the kept text, not on the Core's file
	if len(seen) != 2 || seen[1] != "edited" {
		t.Fatalf("the editor saw %q", seen)
	}
	key(h, "w") // writes the kept file
	if f.written != "edited" {
		t.Fatalf("written %q", f.written)
	}
}

func TestCustomizeSkillEditRefusesReadOnlySkills(t *testing.T) {
	f := newExt()
	f.skills = []api.SkillInfo{{Name: "review", Source: "cache", Enabled: true}}
	f.skillRO = true
	h := rigExt(t, f, func(string) (string, error) { t.Fatal("the editor must not open"); return "", nil })
	goTo(h, keys.ActGoCustomize)
	tabs(h, 3)
	key(h, "e")
	want(t, h, "cannot be edited")
}

// ---- settings (Requirements 21.143 to 21.146) ----

func openGeneral(t *testing.T, f *extFake) *app.Headless {
	h := rigExt(t, f, nil)
	goTo(h, keys.ActGoSettings)
	return h
}

// selectRow moves the selection to the row that starts with text.
var fillRE = regexp.MustCompile(`\x1b\[(7|48;[0-9;]+)m`)

func selectRow(t *testing.T, h *app.Headless, text string) {
	t.Helper()
	for i := 0; i < 40; i++ {
		// The selected row is drawn on the selection fill.
		for _, l := range strings.Split(h.View(), "\n") {
			if fillRE.MatchString(l) && strings.Contains(sgr.ReplaceAllString(l, ""), text) {
				return
			}
		}
		key(h, "down")
	}
	t.Fatalf("no row %q:\n%s", text, screen(h))
}

func TestSettingsWebSearchValues(t *testing.T) {
	f := newExt()
	h := openGeneral(t, f)
	wantRow(t, h, "Web search", "Ask on first use")
	for choice, check := range map[string]func() bool{
		"Exa":    func() bool { return jsonOf(f.cfg["websearch"]) == `{"provider":"exa"}` },
		"Tavily": func() bool { return jsonOf(f.cfg["websearch"]) == `{"provider":"tavily"}` },
		"Off":    func() bool { return jsonOf(f.cfg["websearch"]) == `false` },
	} {
		selectRow(t, h, "Web search")
		key(h, "enter")
		typeText(h, choice)
		key(h, "enter")
		if !check() {
			t.Fatalf("%s: config %v", choice, f.cfg)
		}
		wantRow(t, h, "Web search", choice)
	}
	selectRow(t, h, "Web search")
	key(h, "enter")
	typeText(h, "Ask")
	key(h, "enter")
	if _, ok := f.cfg["websearch"]; ok {
		t.Fatalf("the key was not removed: %v", f.cfg)
	}
	wantRow(t, h, "Web search", "Ask on first use")
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestSettingsFormattersOffBuiltInAndCustom(t *testing.T) {
	f := newExt()
	h := openGeneral(t, f)
	wantRow(t, h, "Formatters", "○ Off")
	selectRow(t, h, "Formatters")
	key(h, "enter")
	typeText(h, "Built-in")
	key(h, "enter")
	if f.cfg["formatters"] != true {
		t.Fatalf("config %v", f.cfg)
	}
	wantRow(t, h, "Formatters", "Built-in")
	selectRow(t, h, "Formatters")
	key(h, "enter")
	typeText(h, "Add a custom")
	key(h, "enter")
	typeText(h, "gofmt2")
	key(h, "enter")
	typeText(h, "gofmt -w $FILE")
	key(h, "enter")
	typeText(h, ".go,.mod")
	key(h, "enter")
	wantRow(t, h, "Formatters", "Built-in and custom (1)")
	want(t, h, "gofmt2")
	wantRow(t, h, "gofmt2", "gofmt -w $FILE", ".go .mod")
	// Turn the entry off: the disabled flag is written.
	selectRow(t, h, "    gofmt2")
	key(h, "enter")
	typeText(h, "Turn on or off")
	key(h, "enter")
	want(t, h, "disabled")
	mode, entries := pages.ParseFormatters(api.Config{"formatters": json.RawMessage(jsonOf(f.cfg["formatters"]))})
	if mode != pages.FormattersCustom || len(entries) != 1 || !entries[0].Disabled || entries[0].Name != "gofmt2" {
		t.Fatalf("%v %+v", mode, entries)
	}
}

func TestSettingsRejectedValueShowsCoreMessageAndKeepsPrevious(t *testing.T) {
	f := newExt()
	f.cfg["websearch"] = map[string]any{"provider": "exa"}
	f.patchEcho = nil
	f.fail["PatchConfig"] = &api.APIError{Status: 400, Message: "invalid websearch provider", Method: "PATCH", Path: "/api/config"}
	h := openGeneral(t, f)
	wantRow(t, h, "Web search", "Exa")
	selectRow(t, h, "Web search")
	key(h, "enter")
	typeText(h, "Tavily")
	key(h, "enter")
	want(t, h, "x Error", "invalid websearch provider")
	key(h, "esc") // closes the error card; the field keeps its own error line
	want(t, h, "^ invalid websearch provider")
	wantRow(t, h, "Web search", "Exa")
}

func TestSettingsPageLabelsFollowTheWebFixture(t *testing.T) {
	var got []string
	for _, p := range pages.SettingsPages {
		got = append(got, p.Label)
	}
	if strings.Join(got, ",") != "General,Appearance,Models,Providers,Security knowledge graph,Projects,MCP,Plugins,Skills,Saved approvals" {
		t.Fatal(got)
	}
}

func TestCustomizeSkillEditWithoutEditorShowsTheCause(t *testing.T) {
	f := newExt()
	f.skills = []api.SkillInfo{{Name: "review", Source: "global", Enabled: true}}
	f.skillText = "old"
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	app.RegisterPageEffects(runner, f)
	reg := app.NewRegistry()
	pages.Register(reg, pages.Options{})
	noEditors(t)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }, Getenv: func(string) string { return "" }}, 120, 36)
	goTo(h, keys.ActGoCustomize)
	tabs(h, 3)
	key(h, "e")
	want(t, h, "The editor failed")
	if f.called("WriteSkillFile") != 0 {
		t.Fatal("a file was written without an edit")
	}
	if toasts := h.State().Toasts; len(toasts) == 0 || !strings.Contains(toasts[len(toasts)-1].Text, "Could not open the editor") {
		t.Fatalf("toasts %+v", toasts)
	}
}

// noEditors makes the test machine look like it has no default editor.
func noEditors(t *testing.T) {
	old := term.LookPath
	term.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { term.LookPath = old })
}
