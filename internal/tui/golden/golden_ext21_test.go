package golden

// Golden frames of the closing-parity features (Requirement 21): the Session_Tab
// strip in three positions, the Stats, not found and gallery screens, the
// terminal panel tabs, the Diff_Viewer with Review_Marks, the Composer footer
// and pending attachment chips, the dialogs of the `Open`, `Fork`, `Skills`,
// MCP, export and worktree name flows, the Shell_Output_Dialog and the todo
// and subagent tool rows.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/routes"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var _ = composerui.NewController

const bigDiff = "--- a/internal/parser/parser.go\n+++ b/internal/parser/parser.go\n@@ -10,4 +10,5 @@ func parse() {\n \tx := 1\n-\ty := 2\n+\ty := 3\n+\tz := 4\n \treturn x\n"

var diffFiles = []wire.FileChange{
	{Path: "internal/parser/parser.go", Status: "modified", Additions: 2, Deletions: 1, Patch: bigDiff},
	{Path: "internal/parser/lexer.go", Status: "modified", Additions: 2, Deletions: 1,
		Patch: strings.ReplaceAll(strings.ReplaceAll(bigDiff, "parser.go", "lexer.go"), "y := 3", "y := 9")},
	{Path: "README.md", Status: "added", Additions: 2, Deletions: 0,
		Patch: "--- /dev/null\n+++ b/README.md\n@@ -0,0 +1,2 @@\n+# Parser\n+Reads tokens.\n"},
}

// fakeCore21 is fakeCore plus the endpoints of the Requirement 21 screens and
// dialogs: stats, shells, MCP, skills, worktrees, diff and export.
func fakeCore21(t *testing.T) *api.Client {
	t.Helper()
	list := func(v any) any { return map[string]any{"data": v} }
	exit := 0
	// The Shells tab measures the age of a command with the wall clock, so the
	// start times are relative to it.
	now := time.Now().UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = list([]any{})
		p := r.URL.Path
		switch {
		case p == "/api/session" && r.Method == http.MethodGet:
			out = list(sessionInfos)
		case p == "/api/session/"+session1 && r.Method == http.MethodGet:
			out = sessionInfos[0]
		case p == "/api/model":
			out = list(modelEntries)
		case p == "/api/agent":
			out = list(agentEntries)
		case p == "/api/provider":
			out = list(providerEntries)
		case p == "/api/project":
			out = list([]api.Project{
				{ID: "p1", Root: fixedDir, Name: "proj", Current: true, Git: true, TimeCreated: baseMS - 1000, LastUsed: baseMS - 1000},
				{ID: "p2", Root: "/home/u/docs", Name: "docs", Git: true, TimeCreated: baseMS - 2000, LastUsed: baseMS - 7200000},
			})
		case p == "/api/session/"+session1+"/stats":
			out = api.SessionStats{AssistantMessages: 7, UserMessages: 6, Input: 12840, Output: 3150, Reasoning: 920,
				CacheRead: 40200, CacheWrite: 1800, Cost: 0.4213, Limit: 200000, Model: "m1", Provider: "acme"}
		case p == "/api/session/"+session1+"/context":
			out = api.ContextUsage{Model: "m1", Limit: 200000, Used: 16000, Measured: true}
		case p == "/api/session/"+session1+"/diff":
			out = map[string]any{"files": diffFiles}
		case p == "/api/shell":
			out = list([]api.ShellInfo{
				{ID: "sh1", Command: "go test ./...", SessionID: session1, Status: "running", Started: now - 90000},
				{ID: "sh2", Command: "make build", SessionID: session1, Status: "exited", ExitCode: &exit, Started: now - 3600000},
			})
		case p == "/api/shell/sh2":
			// An ended shell: the dialog reads it once and does not poll.
			out = api.ShellRecord{ID: "sh2", Command: "make build", Status: "exited", ExitCode: &exit, Size: 70000}
		case p == "/api/shell/sh2/output":
			out = api.ShellOutputPage{Output: "go build ./cmd/bellu\ngo vet ./...\nbuild ok\n", Cursor: 70000, Size: 70000}
		case p == "/api/mcp":
			out = list([]api.MCPStatus{
				{Name: "github", Status: "connected", Tools: 12},
				{Name: "linear", Status: "failed", Error: "connection refused"},
				{Name: "notion", Status: "failed", Auth: "required"},
				{Name: "sentry", Status: "disabled"},
			})
		case p == "/api/skill":
			out = map[string]any{"skills": []api.SkillInfo{
				{Name: "review", Description: "Review a change for defects", Source: "project", Enabled: true},
				{Name: "release-notes", Description: "Draft release notes from commits", Source: "user", Enabled: true},
				{Name: "triage", Description: "Sort incoming reports", Source: "plugin", Enabled: true},
			}}
		case p == "/api/worktree":
			out = list([]api.Worktree{{Directory: "/home/u/proj", Branch: "main", Head: "a1b2c3d"},
				{Directory: "/home/u/proj-wt/fix-lexer", Branch: "fix-lexer", Head: "9f8e7d6"}})
		case strings.HasSuffix(p, "/message"):
			out = list([]any{})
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

// ext21Opts selects the preferences a scene runs with.
type ext21Opts struct {
	tabs    string
	gallery bool
	init    []func(*store.State)
}

// newExt21App is newExtApp with the registry of the Requirement 21 features:
// the routed screens, the dialog effects and the diff effect.
func newExt21App(t *testing.T, sz size, o ext21Opts) *app.Headless {
	t.Helper()
	client := fakeCore21(t)
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	prof := theme.Profile{Mode: theme.Dark, Depth: theme.Truecolor, Theme: th.Theme()}
	reg := app.NewRegistry()
	runner := &app.Runner{API: client, Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in golden tests") }}
	scope := home.Scope{Path: fixedDir}
	ctrl := home.NewController(client, scope, nil)
	ctrl.Register(runner)
	composerui.NewController(client, nil).Register(runner)
	home.Register(reg, home.New(ctrl, home.Options{
		Version: "0.0.0-test", Path: fixedDir, Scope: scope, ProviderDialog: app.DialogProvider,
	}))
	session.Register(reg, session.Deps{Files: statefiles.NewMemory(), Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: client, Dir: t.TempDir()})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: client,
		ConfigPaths: func() []string { return []string{"/home/u/.config/bellu/bellu.json"} }})
	app.RegisterProviderDialogs(reg, runner, client)
	app.RegisterShellEffects(runner, app.ShellEffects{})
	app.RegisterExtendedDialogs(reg, runner, app.ExtendedDialogs{API: client, Stash: statefiles.NewMemory(), NoColor: func() bool { return false }})
	app.RegisterPanels(reg, app.Panels{Profile: prof})
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: client})
	app.RegisterDialogEffects21(runner, client)
	app.RegisterDiffEffects(runner, client)
	pages.Register(reg, pages.Options{})
	routes.Install(reg)
	app.RegisterPageEffects(runner, client)
	p := prefs.Default()
	p.Ext = map[string]any{}
	if o.tabs != "" {
		p.Ext[prefs.KeyTabsPosition] = o.tabs
	}
	if o.gallery {
		p.Ext[prefs.KeyGallery] = true
	}
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: p, Init: func(st *store.State) {
		for _, f := range o.init {
			f(st)
		}
	}}, sz.w, sz.h)
	h.SendAll(
		api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Providers: providerEntries, Models: modelEntries},
		store.SessionsLoaded{Sessions: sessionInfos},
	)
	return h
}

func pressMod21(h *app.Headless, code rune, mod tea.KeyMod) {
	h.Send(tea.KeyPressMsg{Code: code, Mod: mod})
}

func TestExt21TabStripPositions(t *testing.T) {
	for _, pos := range []string{"horizontal", "vertical"} {
		pos := pos
		t.Run(pos, func(t *testing.T) {
			eachSize(t, "ext21_tabs_"+pos, func(t *testing.T, sz size) *app.Headless {
				h := newExt21App(t, sz, ext21Opts{tabs: pos})
				openSession(h, chatMessages()...)
				for _, id := range []string{"s2", "s3"} {
					h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}})
				}
				h.Send(app.RunAction{Action: keys.ActTabPrev})
				return h
			})
		})
	}
}

func TestExt21Screens(t *testing.T) {
	t.Run("stats", func(t *testing.T) {
		eachSize(t, "ext21_stats", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{})
			openSession(h, chatMessages()...)
			h.Send(app.RunAction{Action: keys.ActRouteStats})
			return h
		})
	})
	t.Run("not_found", func(t *testing.T) {
		eachSize(t, "ext21_not_found", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{})
			h.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: "plugin.demo"}})
			return h
		})
	})
	t.Run("gallery", func(t *testing.T) {
		eachSize(t, "ext21_gallery", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{gallery: true})
			h.Send(app.RunAction{Action: keys.ActRouteGallery})
			return h
		})
	})
}

func TestExt21TerminalPanelTabs(t *testing.T) {
	for _, tab := range []string{"terminals", "shells", "subagents"} {
		tab := tab
		t.Run(tab, func(t *testing.T) {
			eachSize(t, "ext21_terminal_"+tab, func(t *testing.T, sz size) *app.Headless {
				h := newExt21App(t, sz, ext21Opts{})
				openSession(h, chatMessages()...)
				if tab == "terminals" {
					openDialog(h, panels.KindTerminal)
					return h
				}
				// The tab row action has no default chord (palette only); it
				// opens the panel with the focus on the tab row.
				h.Send(app.RunAction{Action: keys.ActTerminalTabs})
				pressMod21(h, tea.KeyRight, 0)
				if tab == "subagents" {
					pressMod21(h, tea.KeyRight, 0)
				}
				return h
			})
		})
	}
}

func TestExt21DiffViewerMarks(t *testing.T) {
	eachSize(t, "ext21_diff_marks", func(t *testing.T, sz size) *app.Headless {
		// The Review_Marks live for the TUI run; each scene starts without any.
		saved := timeline.Marks
		timeline.Marks = timeline.NewReviewMarks()
		t.Cleanup(func() { timeline.Marks = saved })
		h := newExt21App(t, sz, ext21Opts{})
		openSession(h, chatMessages()...)
		h.Send(app.RunAction{Action: keys.ActDiffOpen})
		h.Send(tea.KeyPressMsg{Code: 'm', Text: "m"})
		h.Send(app.RunAction{Action: keys.ActDiffFileNext})
		return h
	})
}

func TestExt21ComposerFooterAndPendingChips(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(img, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("session_footer", func(t *testing.T) {
		eachSize(t, "ext21_footer", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{init: []func(*store.State){func(st *store.State) {
				st.Selection = store.ModelSelection{Model: wire.ModelRef{ProviderID: "acme", ModelID: "m1"}, Effort: "high"}
			}}})
			openSession(h, chatMessages()...)
			typeText(h, "next step")
			return h
		})
	})
	t.Run("home_pending", func(t *testing.T) {
		eachSize(t, "ext21_pending_chips", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{})
			h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
			h.Send(tea.PasteMsg{Content: img})
			return h
		})
	})
	_ = composer.PendingMark
}

func TestExt21Dialogs(t *testing.T) {
	forkMsgs := func() []wire.MessageWithParts {
		return []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Why does the parser drop the last token?")),
			message("m2", "assistant", 2, text("p2", "m2", "The loop stops one early.")),
			message("m3", "user", 3, text("p3", "m3", "Fix the parser and add a test.")),
			message("m4", "assistant", 4, text("p4", "m4", "Done.")),
		}
	}
	cases := []struct {
		name  string
		kind  store.DialogKind
		args  map[string]string
		after func(*app.Headless)
	}{
		{"open", dialogs.KindOpen, nil, nil},
		{"fork", dialogs.KindFork, nil, nil},
		{"skills", dialogs.KindSkills, nil, nil},
		{"mcp", dialogs.KindMCP, nil, nil},
		{"export", dialogs.KindExportOptions, nil, nil},
		{"export_result", dialogs.KindExportResult, map[string]string{"path": "/home/u/proj/fix-the-parser.md", "size": "2048"}, nil},
		{"export_error", dialogs.KindExportResult, map[string]string{"error": "permission denied: /home/u/proj"}, nil},
		{"worktree_name", dialogs.KindWorktreeName, nil, nil},
		{"shell_output", dialogs.KindShellOutput, map[string]string{"id": "sh2", "command": "make build"}, nil},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			eachSize(t, "ext21_dialog_"+c.name, func(t *testing.T, sz size) *app.Headless {
				h := newExt21App(t, sz, ext21Opts{})
				openSession(h, forkMsgs()...)
				args := map[string]string{"session_id": session1}
				for k, v := range c.args {
					args[k] = v
				}
				h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: c.kind, Args: args}})
				return h
			})
		})
	}
}

func TestExt21TimelineRows(t *testing.T) {
	t.Run("todo", func(t *testing.T) {
		eachSize(t, "ext21_todo_row", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{})
			openSession(h,
				message("m1", "user", 1, text("p1", "m1", "Track the work")),
				message("m2", "assistant", 2, toolPart("t1", "m2", "todo", "completed",
					map[string]any{"todos": []map[string]string{
						{"content": "Read the parser", "status": "completed", "priority": "high"},
						{"content": "Fix the loop bound", "status": "in_progress", "priority": "high"},
						{"content": "Drop the old lexer", "status": "cancelled", "priority": "low"},
						{"content": "Add a test", "status": "pending", "priority": "medium"},
					}}, map[string]any{"output": "ok"})))
			return h
		})
	})
	t.Run("subagent", func(t *testing.T) {
		eachSize(t, "ext21_subagent_row", func(t *testing.T, sz size) *app.Headless {
			h := newExt21App(t, sz, ext21Opts{})
			openSession(h,
				message("m1", "user", 1, text("p1", "m1", "Review it")),
				message("m2", "assistant", 2, toolPart("t1", "m2", "subagent", "completed",
					map[string]any{"agent": "review", "description": "Review the parser change"},
					map[string]any{"output": "no defects", "metadata": map[string]any{
						"session_id": "child1", "model": "m1", "cost": 0.0123}})))
			return h
		})
	})
}
