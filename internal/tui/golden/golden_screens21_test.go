package golden

// Golden frames of the closed parity rows of Requirement 21: Startup_Splash,
// Error_Screen, Diagnostics_Screen, Update dialog, Customize tabs, BOM tabs,
// scanner actions, Settings General, the setup line and the projects and MCP
// sidebar sections.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// scr21Core is fakeCore plus the answers of extra, keyed by request path.
func scr21Core(t *testing.T, extra map[string]any) *api.Client {
	t.Helper()
	list := func(v any) any { return map[string]any{"data": v} }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = list([]any{})
		if v, ok := extra[r.URL.Path]; ok && r.Method == http.MethodGet {
			out = v
		} else {
			switch {
			case r.URL.Path == "/api/session" && r.Method == http.MethodGet:
				out = list(sessionInfos)
			case r.URL.Path == "/api/session/"+session1 && r.Method == http.MethodGet:
				out = sessionInfos[0]
			case r.URL.Path == "/api/model":
				out = list(modelEntries)
			case r.URL.Path == "/api/agent":
				out = list(agentEntries)
			case r.URL.Path == "/api/provider":
				out = list(providerEntries)
			case r.URL.Path == "/api/project":
				out = list([]api.Project{{ID: "p1", Root: fixedDir, Name: "proj", Current: true, Git: true, TimeCreated: baseMS - 1000}})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	c, err := api.New(srv.URL, "u", "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// newScr21App is the app of cmd/bellu on scr21Core with the sidebar shown.
func newScr21App(t *testing.T, sz size, extra map[string]any) *app.Headless {
	t.Helper()
	client := scr21Core(t, extra)
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	prof := theme.Profile{Mode: theme.Dark, Depth: theme.Truecolor, Theme: th.Theme()}
	files := statefiles.NewMemory()
	files.SetSidebarVisible(true)
	reg := app.NewRegistry()
	runner := &app.Runner{API: client, Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in golden tests") }}
	scope := home.Scope{Path: fixedDir}
	ctrl := home.NewController(client, scope, nil)
	ctrl.Register(runner)
	home.Register(reg, home.New(ctrl, home.Options{
		Version: "0.0.0-test", Path: fixedDir, Scope: scope, ProviderDialog: app.DialogProvider,
	}))
	session.Register(reg, session.Deps{Files: files, Profile: prof})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterProviderDialogs(reg, runner, client)
	pages.Register(reg, pages.Options{})
	app.RegisterPageEffects(runner, client)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default()}, sz.w, sz.h)
	h.SendAll(
		api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Providers: providerEntries, Models: modelEntries},
		store.SessionsLoaded{Sessions: sessionInfos},
	)
	return h
}

func scr21Page(h *app.Headless, page string) {
	h.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: page}})
}

func scr21Key(h *app.Headless, code rune) { h.Send(tea.KeyPressMsg{Code: code}) }

// scr21Draw checks and compares rows drawn by a widget outside the app model.
func scr21Draw(t *testing.T, rows []string, sz size, name string) {
	t.Helper()
	g := termtest.ParseANSI(strings.Join(rows, "\n"), sz.w, sz.h)
	for i, row := range g.Rows() {
		if w := len([]rune(row)); w > sz.w {
			t.Fatalf("%s: row %d is %d cells wide, limit %d", name, i+1, w, sz.w)
		}
	}
	termtest.Golden(t, goldenDir, name, g)
}

var scr21Clock = time.UnixMilli(baseMS)

func TestScr21Splash(t *testing.T) {
	for _, st := range []string{"connecting", "loading", "error"} {
		st := st
		t.Run(st, func(t *testing.T) {
			for _, sz := range sizes {
				var s screens.Splash
				s.OnDelay(scr21Clock)
				switch st {
				case "loading":
					s.SetConnected()
				case "error":
					s.SetError("The Core cannot be reached at http://127.0.0.1:4096.")
				}
				rows := screens.SplashLines(sz.w, sz.h, screens.PainterFor("dark"), &s, "⠋")
				scr21Draw(t, rows, sz, "scr21_splash_"+st+"_"+sizeName(sz))
			}
		})
	}
}

func TestScr21ErrorScreen(t *testing.T) {
	for _, sz := range sizes {
		c := &screens.Crash{Message: "runtime error: index out of range [3] with length 3",
			Stack:   "goroutine 1 [running]:\nmain.render(...)\n\t/src/view.go:42 +0x1d\nmain.update(...)\n\t/src/model.go:17 +0x2c",
			Version: "0.0.0-test", OS: "linux/amd64", Term: "xterm-256color", Dark: true}
		scr21Draw(t, c.Render(sz.w, sz.h), sz, "scr21_error_screen_"+sizeName(sz))
	}
}

func TestScr21Diagnostics(t *testing.T) {
	f := []screens.Failure{
		screens.FailureFromError("GET", "/api/skill", &api.APIError{Status: 503, Message: "skills are loading"}, "1.4.0", scr21Clock),
		screens.FailureFromError("GET", "/api/mcp", errors.New("connection refused"), "1.4.0", scr21Clock),
	}
	for _, sz := range sizes {
		d := screens.NewDiagnostics(f, screens.PainterFor("dark"))
		scr21Draw(t, d.Render(min(sz.w, 70), min(sz.h, 16)), size{min(sz.w, 70), min(sz.h, 16)}, "scr21_diagnostics_"+sizeName(sz))
	}
}

func TestScr21UpdateDialog(t *testing.T) {
	for _, st := range []string{"available", "current", "checking"} {
		st := st
		t.Run(st, func(t *testing.T) {
			for _, sz := range sizes {
				latest := map[string]string{"available": "1.5.0", "current": "1.4.0", "checking": ""}[st]
				u := screens.NewUpdate("1.4.0", latest, screens.PainterFor("dark"), false, func() time.Time { return scr21Clock })
				w, h := min(sz.w, 64), min(sz.h, 14)
				scr21Draw(t, u.Render(w, h), size{w, h}, "scr21_update_"+st+"_"+sizeName(sz))
			}
		})
	}
}

func TestScr21CustomizeTabs(t *testing.T) {
	extra := map[string]any{
		"/api/skill":   map[string]any{"skills": []api.SkillInfo{{Name: "review", Description: "Reviews code", Source: "project", Enabled: true}, {Name: "notes", Description: "Writes notes", Source: "user"}}},
		"/api/command": map[string]any{"data": []api.CommandInfo{{Name: "init", Description: "Create AGENTS.md", Source: "builtin"}}},
		"/api/mcp":     map[string]any{"data": []api.MCPStatus{{Name: "github", Status: "connected", Tools: 12}}},
		"/api/plugin":  map[string]any{"data": []api.PluginStatus{{Name: "fmt", Status: "running", Tools: []string{"fmt"}}}},
	}
	for _, tab := range []struct {
		name   string
		rights int
	}{{"all", 0}, {"skills", 3}, {"rules", 5}} {
		tab := tab
		t.Run(tab.name, func(t *testing.T) {
			eachSize(t, "scr21_customize_"+tab.name, func(t *testing.T, sz size) *app.Headless {
				h := newScr21App(t, sz, extra)
				scr21Page(h, app.PageCustomize)
				for i := 0; i < tab.rights; i++ {
					h.Send(app.RunAction{Action: keys.ActAgentNext})
				}
				return h
			})
		})
	}
}

func TestScr21BOMTabs(t *testing.T) {
	extra := map[string]any{
		"/api/experimental/sbom": map[string]any{"items": []api.SBOMAsset{{AssetID: "repo", PackageCount: 3, Ecosystems: map[string]int{"go": 3}}}},
		"/api/experimental/bom/ai": api.BOMDocument{Kind: "ai", Components: []api.BOMComponent{
			{Type: "model", Name: "claude-sonnet", Version: "4"}, {Type: "agent", Name: "reviewer"}}},
	}
	for _, tab := range []struct {
		name   string
		rights int
	}{{"sbom", 0}, {"ai", 1}, {"cloud", 2}} {
		tab := tab
		t.Run(tab.name, func(t *testing.T) {
			eachSize(t, "scr21_bom_"+tab.name, func(t *testing.T, sz size) *app.Headless {
				h := newScr21App(t, sz, extra)
				scr21Page(h, app.PageBOM)
				for i := 0; i < tab.rights; i++ {
					scr21Key(h, tea.KeyRight)
				}
				return h
			})
		})
	}
}

func TestScr21ScannerActions(t *testing.T) {
	extra := map[string]any{
		"/api/experimental/scans/scanners": api.ScannerPage{Items: []api.Scanner{{Name: "bellu-scan", Kind: "sast", Version: "1.0", License: "MIT"}}},
		"/api/experimental/scans/projects": api.ScanRootPage{Available: true, Items: []api.ScanRoot{
			{Path: fixedDir, Source: "project", Status: "idle", AutoScan: true, Severity: map[string]int{"critical": 1, "high": 2}},
			{Path: "/home/u/other", Source: "root", Status: "idle", Severity: map[string]int{}}}},
	}
	eachSize(t, "scr21_scanners", func(t *testing.T, sz size) *app.Headless {
		h := newScr21App(t, sz, extra)
		scr21Page(h, app.PageScanners)
		return h
	})
}

func TestScr21SettingsGeneral(t *testing.T) {
	extra := map[string]any{"/api/config": map[string]any{"websearch": map[string]any{"provider": "exa"}}}
	eachSize(t, "scr21_settings_general", func(t *testing.T, sz size) *app.Headless {
		h := newScr21App(t, sz, extra)
		scr21Page(h, app.PageSettings)
		return h
	})
}

func TestScr21SetupLine(t *testing.T) {
	extra := map[string]any{"/api/setup/status": api.SetupStatus{Done: 2}}
	extra["/api/setup/status"] = map[string]any{
		"steps": map[string]bool{"provider": true, "intel": false, "project": true}, "done": 2, "finished": false, "dismissed": false}
	eachSize(t, "scr21_setup_line", func(t *testing.T, sz size) *app.Headless {
		h := newScr21App(t, sz, extra)
		h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
		return h
	})
}

func TestScr21SidebarProjectsAndMCP(t *testing.T) {
	t.Cleanup(func() { app.SetSidebarMCPServers(nil) })
	eachSize(t, "scr21_sidebar", func(t *testing.T, sz size) *app.Headless {
		app.SetSidebarMCPServers([]api.MCPStatus{
			{Name: "github", Status: "connected"}, {Name: "broken", Status: "failed", Error: "boom"},
			{Name: "linear", Status: "needs_auth", Auth: "required"}, {Name: "off", Status: "disabled"}})
		h := newScr21App(t, sz, nil)
		openSession(h, chatMessages()...)
		h.SendAll(
			app.SidebarProjectsLoaded{Projects: []api.Project{{ID: "p1", Name: "proj", Current: true}, {ID: "p2", Name: "docs"}}},
			app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{
				{ID: session1, ProjectID: "p1", Title: "Fix the parser"}, {ID: "s2", ProjectID: "p1", Title: "Write release notes"}}},
		)
		return h
	})
}
