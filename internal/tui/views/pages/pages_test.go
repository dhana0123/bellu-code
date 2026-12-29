package pages_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var t0 = time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

// fake is a Core double. Fields set an error for one call; calls records the
// writes.
type fake struct {
	mu       sync.Mutex
	projects []api.Project
	skills   []api.SkillInfo
	mcp      []api.MCPStatus
	cfg      map[string]any
	findings []api.Finding
	assets   []api.SBOMAsset
	packages []api.SBOMPackage
	roots    api.ScanRootPage
	scanners api.ScannerPage

	fail  map[string]error // by method name, consumed on use unless sticky
	stick map[string]bool
	calls []string
	// patchEcho, when set, replaces the config the Core returns for a write.
	patchEcho func(patch map[string]any) map[string]any
}

func newFake() *fake {
	return &fake{fail: map[string]error{}, stick: map[string]bool{}, cfg: map[string]any{"model": "openai/gpt-x"}}
}

func (f *fake) rec(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	if err := f.fail[name]; err != nil {
		if !f.stick[name] {
			delete(f.fail, name)
		}
		return err
	}
	return nil
}

func (f *fake) called(prefix string) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fake) config() api.Config {
	out := api.Config{}
	for k, v := range f.cfg {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

func merge(dst map[string]any, patch map[string]any) {
	for k, v := range patch {
		if m, ok := v.(map[string]any); ok {
			sub, _ := dst[k].(map[string]any)
			if sub == nil {
				sub = map[string]any{}
			}
			merge(sub, m)
			dst[k] = sub
			continue
		}
		if v == nil {
			delete(dst, k)
		} else {
			dst[k] = v
		}
	}
}

func (f *fake) Projects(context.Context) ([]api.Project, error) {
	if err := f.rec("Projects"); err != nil {
		return nil, err
	}
	return append([]api.Project(nil), f.projects...), nil
}
func (f *fake) AddProject(_ context.Context, in api.AddProject) (api.Project, error) {
	if err := f.rec("AddProject " + in.Path); err != nil {
		return api.Project{}, err
	}
	p := api.Project{ID: "new", Name: filepath.Base(in.Path), Root: in.Path}
	f.projects = append(f.projects, p)
	return p, nil
}
func (f *fake) RemoveProject(_ context.Context, id string) error {
	if err := f.rec("RemoveProject " + id); err != nil {
		return err
	}
	var keep []api.Project
	for _, p := range f.projects {
		if p.ID != id {
			keep = append(keep, p)
		}
	}
	f.projects = keep
	return nil
}
func (f *fake) Skills(context.Context) ([]api.SkillInfo, error) {
	if err := f.rec("Skills"); err != nil {
		return nil, err
	}
	return append([]api.SkillInfo(nil), f.skills...), nil
}
func (f *fake) Commands(context.Context, string) ([]api.CommandInfo, error) {
	return []api.CommandInfo{{Name: "init", Description: "set up", Source: "builtin"}}, f.rec("Commands")
}
func (f *fake) Agents(context.Context) ([]wire.AgentEntry, error) {
	return []wire.AgentEntry{{Name: "build", Mode: "primary", Builtin: true}, {Name: "explore", Mode: "subagent", Builtin: true}}, f.rec("Agents")
}
func (f *fake) MCP(context.Context) ([]api.MCPStatus, error) {
	if err := f.rec("MCP"); err != nil {
		return nil, err
	}
	return append([]api.MCPStatus(nil), f.mcp...), nil
}
func (f *fake) Plugins(context.Context) ([]api.PluginStatus, error) {
	return []api.PluginStatus{{Name: "fmt", Status: "running"}}, f.rec("Plugins")
}
func (f *fake) UpdateSkill(_ context.Context, name string, on bool) (api.SkillInfo, error) {
	if err := f.rec("UpdateSkill " + name); err != nil {
		return api.SkillInfo{}, err
	}
	for i := range f.skills {
		if f.skills[i].Name == name {
			f.skills[i].Enabled = on
			return f.skills[i], nil
		}
	}
	return api.SkillInfo{}, nil
}
func (f *fake) CreateSkill(_ context.Context, in api.CreateSkill) (api.SkillInfo, error) {
	if err := f.rec("CreateSkill " + in.Name); err != nil {
		return api.SkillInfo{}, err
	}
	s := api.SkillInfo{Name: in.Name, Source: "global", Enabled: true}
	f.skills = append(f.skills, s)
	return s, nil
}
func (f *fake) InstallSkill(_ context.Context, in api.InstallSkill) (api.SkillInfo, error) {
	if err := f.rec("InstallSkill " + in.Name + " " + in.URL); err != nil {
		return api.SkillInfo{}, err
	}
	s := api.SkillInfo{Name: in.Name, Source: "cache", Enabled: true}
	f.skills = append(f.skills, s)
	return s, nil
}
func (f *fake) CreateMCP(_ context.Context, in api.CreateMCP) error {
	if err := f.rec("CreateMCP " + in.Name + " " + in.Server.Type); err != nil {
		return err
	}
	f.mcp = append(f.mcp, api.MCPStatus{Name: in.Name, Status: "connected"})
	return nil
}
func (f *fake) Config(context.Context) (api.Config, error) {
	if err := f.rec("Config"); err != nil {
		return nil, err
	}
	return f.config(), nil
}
func (f *fake) PatchConfig(_ context.Context, patch map[string]any) (api.Config, error) {
	if err := f.rec("PatchConfig"); err != nil {
		return nil, err
	}
	if f.patchEcho != nil {
		patch = f.patchEcho(patch)
	}
	if m, ok := patch["mcp"].(map[string]any); ok {
		for name, v := range m {
			for i := range f.mcp {
				if on, _ := v.(map[string]any)["enabled"].(bool); f.mcp[i].Name == name {
					f.mcp[i].Status = map[bool]string{true: "connected", false: "disabled"}[on]
				}
			}
		}
	}
	merge(f.cfg, patch)
	return f.config(), nil
}
func (f *fake) Providers(context.Context) ([]wire.ProviderEntry, error) {
	return []wire.ProviderEntry{{ID: "openai", Name: "OpenAI", Usable: true}, {ID: "x", Name: "Other"}}, f.rec("Providers")
}
func (f *fake) Models(context.Context, string) ([]wire.ModelEntry, error) {
	return []wire.ModelEntry{{ProviderID: "openai", ModelID: "gpt-x", Name: "GPT X"}}, f.rec("Models")
}
func (f *fake) PermissionRules(context.Context, string) ([]api.PermissionRule, error) {
	return []api.PermissionRule{{ID: "r1", Tool: "bash", Pattern: "ls *"}}, f.rec("PermissionRules")
}
func (f *fake) GraphStatus(context.Context) (map[string]json.RawMessage, error) {
	return map[string]json.RawMessage{"state": json.RawMessage(`"ready"`)}, f.rec("GraphStatus")
}
func (f *fake) Findings(context.Context, api.FindingsQuery) (api.FindingsPage, error) {
	if err := f.rec("Findings"); err != nil {
		return api.FindingsPage{}, err
	}
	return api.FindingsPage{Items: f.findings}, nil
}
func (f *fake) SBOMAssets(context.Context) ([]api.SBOMAsset, error) {
	return f.assets, f.rec("SBOMAssets")
}
func (f *fake) SBOMPackages(context.Context, string, int) ([]api.SBOMPackage, error) {
	return f.packages, f.rec("SBOMPackages")
}
func (f *fake) Scanners(context.Context) (api.ScannerPage, error) {
	return f.scanners, f.rec("Scanners")
}
func (f *fake) ScanRoots(context.Context) (api.ScanRootPage, error) {
	return f.roots, f.rec("ScanRoots")
}

// app.API
func (f *fake) Messages(context.Context, string) ([]wire.MessageWithParts, error) { return nil, nil }
func (f *fake) Permissions(context.Context) ([]wire.PermissionRequest, error)     { return nil, nil }
func (f *fake) Questions(context.Context) ([]wire.QuestionRequest, error)         { return nil, nil }
func (f *fake) AllSessions(context.Context) ([]wire.SessionInfo, error)           { return nil, nil }
func (f *fake) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fake) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }

var _ app.PageAPI = (*fake)(nil)

func rig(t *testing.T, f *fake) *app.Headless {
	t.Helper()
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	app.RegisterPageEffects(runner, f)
	reg := app.NewRegistry()
	pages.Register(reg, pages.Options{})
	reg.Dialog(app.DialogProvider, func(app.Env, store.DialogState) *app.DialogEntry { return nil })
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, 110, 30)
}

func goTo(h *app.Headless, a keys.Action) { h.Send(app.RunAction{Action: a}) }

func key(h *app.Headless, name string) {
	k := map[string]tea.KeyPressMsg{
		"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
		"down": {Code: tea.KeyDown}, "up": {Code: tea.KeyUp}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
	}[name]
	if k.Code == 0 {
		r := []rune(name)[0]
		k = tea.KeyPressMsg{Code: r, Text: name}
		if name == "space" {
			k = tea.KeyPressMsg{Code: ' ', Text: " "}
		}
	}
	h.Send(k)
}

func typeText(h *app.Headless, s string) {
	for _, r := range s {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

func screen(h *app.Headless) string { return sgr.ReplaceAllString(h.View(), "") }

func want(t *testing.T, h *app.Headless, subs ...string) {
	t.Helper()
	s := screen(h)
	for _, w := range subs {
		if !strings.Contains(s, w) {
			t.Fatalf("screen lacks %q:\n%s", w, s)
		}
	}
}

// wantRow checks that one screen row holds the parts in order.
func wantRow(t *testing.T, h *app.Headless, parts ...string) {
	t.Helper()
	s := screen(h)
	for _, l := range strings.Split(s, "\n") {
		at, ok := 0, true
		for _, p := range parts {
			i := strings.Index(l[at:], p)
			if i < 0 {
				ok = false
				break
			}
			at += i + len(p)
		}
		if ok {
			return
		}
	}
	t.Fatalf("no row holds %q:\n%s", parts, s)
}

// wantTab checks that the tab with this label is the open one: it is drawn
// on the selection fill.
func wantTab(t *testing.T, h *app.Headless, label string) {
	t.Helper()
	re := regexp.MustCompile(`\x1b\[(7|48;[0-9;]+)m(\x1b\[[0-9;]*m)* ` + regexp.QuoteMeta(label) + ` `)
	if !re.MatchString(h.View()) {
		t.Fatalf("tab %q is not open:\n%s", label, screen(h))
	}
}

func notWant(t *testing.T, h *app.Headless, subs ...string) {
	t.Helper()
	s := screen(h)
	for _, w := range subs {
		if strings.Contains(s, w) {
			t.Fatalf("screen has %q:\n%s", w, s)
		}
	}
}

func twoProjects() []api.Project {
	return []api.Project{
		{ID: "p1", Name: "alpha", Root: "/work/alpha", Current: true},
		{ID: "p2", Name: "beta", Root: "/work/beta"},
	}
}

// ---- destinations and settings pages (Requirements 10.1, 11.1) ----

func fixture(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsPagesMatchWebFixture(t *testing.T) {
	var fx struct {
		Pages []struct{ ID, Label string } `json:"pages"`
	}
	fixture(t, "settings-pages.json", &fx)
	if len(fx.Pages) != len(pages.SettingsPages) {
		t.Fatalf("%d pages, fixture has %d", len(pages.SettingsPages), len(fx.Pages))
	}
	for i, p := range fx.Pages {
		if got := pages.SettingsPages[i]; got.ID != p.ID || got.Label != p.Label {
			t.Errorf("page %d: %v, fixture %v", i, got, p)
		}
	}
}

func TestDestinationsFollowWebNavigationOrder(t *testing.T) {
	var fx struct {
		Destinations []struct{ Path, Label string } `json:"destinations"`
	}
	fixture(t, "navigation.json", &fx)
	idx := map[string]int{}
	for i, d := range app.Destinations {
		idx[d.Title] = i
	}
	byPath := map[string]string{"/": "Home", "/security/findings": "Security Findings", "/security/bom": "Security BOM",
		"/security/scanners": "Security Scanners", "/settings/general": "Settings"}
	last := -1
	for _, d := range fx.Destinations {
		title := byPath[d.Path]
		i, ok := idx[title]
		if !ok {
			t.Fatalf("fixture destination %s has no entry", d.Path)
		}
		if i <= last {
			t.Errorf("%s is out of order", title)
		}
		last = i
	}
	if len(app.Destinations) != 8 {
		t.Fatalf("%d destinations", len(app.Destinations))
	}
}

func TestEveryDestinationReachableFromPalette(t *testing.T) {
	res, _ := keys.Resolve(keys.Defaults(), nil)
	for _, a := range []keys.Action{keys.ActGoProjects, keys.ActGoCustomize, keys.ActGoSettings, keys.ActGoFindings, keys.ActGoBOM, keys.ActGoScanners} {
		found := false
		for _, it := range keys.Palette(res, "").Items {
			found = found || it.Action == a
		}
		if !found {
			t.Errorf("%s is not in the palette", a)
		}
	}
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoScanners)
	if r := h.State().Route; r.Kind != store.RoutePage || r.Page != app.PageScanners {
		t.Fatalf("route %+v", r)
	}
	goTo(h, keys.ActHome)
	if h.State().Route.Kind != store.RouteHome {
		t.Fatal("home")
	}
}

// ---- projects (Requirement 10.8) ----

func TestProjectsListAddRemoveSwitch(t *testing.T) {
	f := newFake()
	f.projects = twoProjects()
	h := rig(t, f)
	goTo(h, keys.ActGoProjects)
	want(t, h, "alpha", "/work/alpha", "beta", "* alpha")

	// Add.
	key(h, "a")
	typeText(h, "/work/gamma")
	key(h, "enter")
	want(t, h, "gamma", "Project added.")
	if f.called("AddProject /work/gamma") != 1 {
		t.Fatal(f.calls)
	}

	// Remove asks first; No keeps the project and calls nothing.
	key(h, "down")
	key(h, "d")
	want(t, h, "Files on disk are not deleted")
	key(h, "n")
	if f.called("RemoveProject") != 0 {
		t.Fatal("removed without confirmation")
	}
	key(h, "d")
	key(h, "y")
	if f.called("RemoveProject p2") != 1 {
		t.Fatal(f.calls)
	}
	notWant(t, h, "beta")
	want(t, h, "Project removed. Files on disk were not deleted.")

	// Switch: the project becomes the first of the state.
	goTo(h, keys.ActGoProjects)
	key(h, "down")
	key(h, "enter")
	if got := h.State().Projects[0].ID; got != "new" {
		t.Fatalf("current project %q", got)
	}
	want(t, h, "* gamma")
}

func TestProjectsCoreRejectionKeepsList(t *testing.T) {
	f := newFake()
	f.projects = twoProjects()
	h := rig(t, f)
	goTo(h, keys.ActGoProjects)
	f.fail["AddProject /nope"] = &api.APIError{Status: 400, Code: "validation_failed", Message: "path is not a directory"}
	key(h, "a")
	typeText(h, "/nope")
	key(h, "enter")
	want(t, h, "path is not a directory", "alpha", "beta")
	if len(h.State().Projects) != 2 {
		t.Fatal("list changed")
	}
	f.fail["RemoveProject p2"] = &api.APIError{Status: 409, Message: "project is busy"}
	key(h, "down")
	key(h, "d")
	key(h, "y")
	want(t, h, "project is busy", "beta")
}

// ---- failed requests: named error, retry, data kept (Requirement 10.11) ----

func TestFailedLoadNamesPageAndRetrySucceeds(t *testing.T) {
	f := newFake()
	f.projects = twoProjects()
	f.fail["Projects"] = errors.New("connection refused")
	h := rig(t, f)
	goTo(h, keys.ActGoProjects)
	want(t, h, "Could not load Projects", "unreachable", "r to retry")
	key(h, "r")
	want(t, h, "alpha", "beta")
	notWant(t, h, "Could not load")

	// A failed reload keeps the data shown.
	f.fail["Projects"] = &api.APIError{Status: 500, Message: "storage failed"}
	key(h, "r")
	want(t, h, "Could not load Projects: storage failed", "alpha")
}

// ---- customize (Requirement 10.10) ----

// tabs presses the tab key n times.
// tabs moves to the next page tab n times. The pages switch tabs on the
// agent-next action, whose default chord is now shift+tab.
func tabs(h *app.Headless, n int) {
	for i := 0; i < n; i++ {
		key(h, "shift+tab")
	}
}

func TestCustomizeListsAndToggles(t *testing.T) {
	f := newFake()
	f.skills = []api.SkillInfo{{Name: "review", Source: "global", Description: "reviews code", Enabled: true}}
	f.mcp = []api.MCPStatus{{Name: "docs", Status: "connected", Tools: 3}}
	h := rig(t, f)
	goTo(h, keys.ActGoCustomize)
	wantTab(t, h, "All")
	want(t, h, "Plugins", "MCPs", "Skills", "Subagents", "Rules", "Commands", "Hooks")
	tabs(h, 3) // All, Plugins, MCPs, Skills
	wantTab(t, h, "Skills")
	want(t, h, "■ review", "reviews code")
	key(h, "space")
	want(t, h, "□ review")
	if f.called("UpdateSkill review") != 1 {
		t.Fatal(f.calls)
	}
	// A failed action shows the Core message and keeps the state.
	f.fail["UpdateSkill review"] = &api.APIError{Status: 409, Message: "skill is locked"}
	key(h, "space")
	want(t, h, "skill is locked", "□ review")
	key(h, "shift+tab") // subagents
	wantTab(t, h, "Subagents")
	want(t, h, "explore", "built-in")
	notWant(t, h, "build  primary")
	tabs(h, 2) // commands
	want(t, h, "/init")
	tabs(h, 4) // hooks, all, plugins, mcp
	wantTab(t, h, "MCPs")
	want(t, h, "■ docs", "3 tools")
	key(h, "space")
	want(t, h, "□ docs")
	if f.called("PatchConfig") != 1 {
		t.Fatal(f.calls)
	}
}

func TestCustomizeCreateAndInstall(t *testing.T) {
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoCustomize)
	tabs(h, 3)
	want(t, h, "No skills.")
	key(h, "n")
	typeText(h, "lint")
	key(h, "enter")
	want(t, h, "■ lint")
	key(h, "i")
	typeText(h, "https://example.com/index.json")
	key(h, "enter")
	typeText(h, "formatter")
	key(h, "enter")
	want(t, h, "■ formatter")
	if f.called("InstallSkill formatter https://example.com/index.json") != 1 {
		t.Fatal(f.calls)
	}
	tabs(h, 7) // around to MCPs
	wantTab(t, h, "MCPs")
	key(h, "n")
	typeText(h, "docs2")
	key(h, "enter")
	typeText(h, "https://mcp.example.com")
	key(h, "enter")
	want(t, h, "docs2")
	if f.called("CreateMCP docs2 remote") != 1 {
		t.Fatal(f.calls)
	}
}

// ---- settings (Requirements 11.1, 11.9 to 11.11) ----

func TestSettingsListsPagesInWebOrder(t *testing.T) {
	h := rig(t, newFake())
	goTo(h, keys.ActGoSettings)
	s := screen(h)
	last := -1
	for _, p := range pages.SettingsPages {
		i := strings.Index(s, p.Label)
		if i < 0 || i < last {
			t.Fatalf("%q missing or out of order:\n%s", p.Label, s)
		}
		last = i
	}
	wantRow(t, h, "Default model (provider/model)", "openai/gpt-x")
}

func TestSettingsWriteShowsCoreValueAndValidationError(t *testing.T) {
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoSettings)
	// The Core normalises what it stores: the page shows the Core's value.
	f.patchEcho = func(p map[string]any) map[string]any {
		if _, ok := p["model"]; ok {
			return map[string]any{"model": "anthropic/claude-core"}
		}
		return p
	}
	key(h, "enter")
	for range "openai/gpt-x" {
		h.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	typeText(h, "anthropic/claude")
	key(h, "enter")
	wantRow(t, h, "Default model (provider/model)", "anthropic/claude-core")
	notWant(t, h, "anthropic/claude\n")

	// A rejected write shows the error next to the field and keeps the value.
	f.patchEcho = nil
	f.fail["PatchConfig"] = &api.APIError{Status: 400, Code: "validation_failed", Message: "model must be provider/model"}
	key(h, "enter")
	typeText(h, "x")
	key(h, "enter")
	wantRow(t, h, "Default model (provider/model)", "anthropic/claude-core")
	want(t, h, "^ model must be provider/model")
	if s := screen(h); strings.Index(s, "^ model must") < strings.Index(s, "Default model") || strings.Index(s, "^ model must") > strings.Index(s, "Title model") {
		t.Fatalf("error is not next to its field:\n%s", s)
	}
	if f.cfg["model"] != "anthropic/claude-core" {
		t.Fatalf("core value changed: %v", f.cfg["model"])
	}

	// Toggle a boolean: the default is shown until the Core confirms.
	key(h, "down")
	key(h, "down")
	key(h, "down")
	wantRow(t, h, "Automatic compaction", "● On")
	key(h, "enter")
	wantRow(t, h, "Automatic compaction", "○ Off")
}

func TestConfigReloadAppliesToOpenSettings(t *testing.T) {
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoSettings)
	want(t, h, "openai/gpt-x")
	f.cfg["model"] = "google/gemini-y" // changed on disk, then reloaded by the Core
	h.Send(api.EventMsg{Type: "config.updated", Data: json.RawMessage(`{}`)})
	want(t, h, "google/gemini-y")
	notWant(t, h, "openai/gpt-x")
}

func TestSettingsOtherPages(t *testing.T) {
	f := newFake()
	f.skills = []api.SkillInfo{{Name: "review", Source: "global", Enabled: true}}
	h := rig(t, f)
	goTo(h, keys.ActGoSettings)
	key(h, "shift+tab") // appearance
	wantRow(t, h, "Theme mode", "system")
	key(h, "enter") // cycles
	wantRow(t, h, "Theme mode", "light")
	key(h, "shift+tab") // models
	want(t, h, "openai/gpt-x  GPT X")
	key(h, "shift+tab") // providers
	wantRow(t, h, "OpenAI", "● connected")
	wantRow(t, h, "Other", "○ not connected")
	key(h, "shift+tab") // knowledge graph
	wantRow(t, h, "state", "\"ready\"")
	for i := 0; i < 4; i++ {
		key(h, "shift+tab")
	}
	want(t, h, "■ review") // skills
	key(h, "shift+tab")
	want(t, h, "bash  ls *") // approvals
}

// ---- security pages (Requirement 10.9) ----

func TestSeverityTokens(t *testing.T) {
	for sev, tok := range map[string]theme.Token{"critical": "error", "high": "error", "medium": "warning",
		"low": "info", "info": "info", "informational": "info", "HIGH": "error"} {
		if got := pages.SeverityToken(sev); got != tok {
			t.Errorf("%s: %s, want %s", sev, got, tok)
		}
	}
}

func TestFindingsShowSeverityColoursAndEmpty(t *testing.T) {
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoFindings)
	want(t, h, pages.EmptyFindings)

	f.findings = []api.Finding{
		{ID: "1", Title: "SQL injection", Severity: "critical", Status: "open", File: "db.go", StartLine: 7},
		{ID: "2", Title: "Weak hash", Severity: "medium", Status: "open", AssetID: "repo"},
		{ID: "3", Title: "Banner", Severity: "low", Status: "open", AssetID: "repo"},
	}
	key(h, "r")
	// Rows: severity bar, short id, status glyph and title; the selected
	// finding opens in the detail pane with its evidence location.
	want(t, h, "▂▄▆█  F-1      ○ SQL injection", "F-2      ○ Weak hash", "F-3      ○ Banner", "[Critical] [○ Open]")
	th, _ := theme.Bellu()
	for text, tok := range map[string]theme.Token{"SQL injection": "error", "Weak hash": "warning", "Banner": "info"} {
		c, err := th.ColorAt(theme.Dark, tok, theme.Truecolor)
		if err != nil {
			t.Fatal(err)
		}
		// The selected row is drawn on the brand fill instead.
		fill := render.BG(theme.BrandFill.R, theme.BrandFill.G, theme.BrandFill.B)
		painted := false
		for _, row := range strings.Split(h.View(), "\n") {
			if strings.Contains(sgr.ReplaceAllString(row, ""), "○ "+text) {
				painted = strings.Contains(row, render.FG(c.R, c.G, c.B)) || text == "SQL injection" && strings.Contains(row, fill)
			}
		}
		if !painted {
			t.Errorf("%s row is not painted with the %s token", text, tok)
		}
	}
	key(h, "s") // critical only
	want(t, h, "SQL injection")
	notWant(t, h, "Weak hash")
}

func TestFindingsUnavailableCore(t *testing.T) {
	f := newFake()
	f.fail["Findings"] = &api.APIError{Status: 404, Message: "findings are not enabled"}
	h := rig(t, f)
	goTo(h, keys.ActGoFindings)
	want(t, h, "Security Findings is not available from this Core")
}

func TestBOMAndScanners(t *testing.T) {
	f := newFake()
	h := rig(t, f)
	goTo(h, keys.ActGoBOM)
	want(t, h, pages.EmptyBOM)
	f.assets = []api.SBOMAsset{{AssetID: "repo-1", PackageCount: 1}}
	f.packages = []api.SBOMPackage{{Name: "left-pad", Version: "1.3.0", Ecosystem: "npm", Licenses: []string{"MIT"}}}
	key(h, "r")
	want(t, h, "repo-1  1 packages", "left-pad", "1.3.0", "npm", "[MIT]")

	goTo(h, keys.ActGoScanners)
	want(t, h, pages.EmptyScanners)
	pct := 40
	f.roots = api.ScanRootPage{Available: true, Items: []api.ScanRoot{{Path: "/work/alpha", Status: "running", Percent: &pct, Severity: map[string]int{"high": 2, "low": 1}}}}
	f.scanners = api.ScannerPage{Items: []api.Scanner{{Name: "bellu-scan", Kind: "vulnerability", Version: "1.0"}}}
	key(h, "r")
	want(t, h, "▸ ▀▀ alpha", "Running 40%", " 3 ", "[■ Cancel]")
}

func TestSecurityFailureNamesPageAndRetries(t *testing.T) {
	f := newFake()
	f.fail["Scanners"] = errors.New("dial tcp: refused")
	h := rig(t, f)
	goTo(h, keys.ActGoScanners)
	want(t, h, "Could not load Security Scanners", "r to retry")
	key(h, "r")
	notWant(t, h, "Could not load")
	want(t, h, pages.EmptyScanners)
}

func TestEscReturnsHome(t *testing.T) {
	h := rig(t, newFake())
	goTo(h, keys.ActGoProjects)
	key(h, "esc")
	if h.State().Route.Kind != store.RouteHome {
		t.Fatal("not home")
	}
}
