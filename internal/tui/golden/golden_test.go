// Package golden holds the golden-frame tests of the terminal UI: Home, the
// Session timeline rows, the tool renderer states, every dialog and the pages,
// each at 80x24 and 120x40 with the Bellu dark theme in truecolor and a fixed
// clock. The frames live under testdata/tui/golden at the repository root.
//
// Regenerate after an intended visual change with:
//
//	go test ./internal/tui/golden -update
package golden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// 2025-01-01 12:00:00 UTC in unix milliseconds: the start of the headless clock.
const baseMS int64 = 1735732800000

const (
	fixedDir = "/home/u/proj"
	session1 = "s1"
)

type size struct{ w, h int }

var sizes = []size{{80, 24}, {120, 40}}

// goldenDir is the repository-root directory of the frames.
var goldenDir = filepath.Join("..", "..", "..", "testdata", "tui", "golden")

var sessionInfos = []wire.SessionInfo{
	{ID: session1, Title: "Fix the parser", ProjectID: "p1", Agent: "build", Directory: fixedDir,
		Model:       &wire.ModelRef{ProviderID: "acme", ModelID: "m1"},
		TokensInput: 500, TimeCreated: baseMS - 7200000, TimeUpdated: baseMS - 60000},
	{ID: "s2", Title: "Write release notes", ProjectID: "p1", Agent: "plan", Directory: fixedDir,
		TimeCreated: baseMS - 86400000, TimeUpdated: baseMS - 3600000},
	{ID: "s3", Title: "Investigate flaky test", ProjectID: "p1", Agent: "build", Directory: fixedDir,
		TimeCreated: baseMS - 172800000, TimeUpdated: baseMS - 90000000},
}

var modelEntries = []wire.ModelEntry{
	{ProviderID: "acme", ModelID: "m1", Name: "Model One", ContextLimit: 1000, OutputLimit: 200, Reasoning: true, ToolCall: true, Efforts: []string{"low", "high"}},
	{ProviderID: "acme", ModelID: "m2", Name: "Model Two", ContextLimit: 200000, OutputLimit: 8000, ToolCall: true},
	{ProviderID: "other", ModelID: "x1", Name: "Other One", ContextLimit: 128000, OutputLimit: 4000, ToolCall: true},
}

var agentEntries = []wire.AgentEntry{
	{Name: "build", Label: "Build", Mode: "primary", Builtin: true, Description: "Builds and edits code"},
	{Name: "plan", Label: "Plan", Mode: "primary", Builtin: true, Description: "Plans without editing"},
	{Name: "review", Label: "Review", Mode: "subagent", Description: "Reviews a change"},
}

var providerEntries = []wire.ProviderEntry{
	{ID: "acme", Name: "Acme AI", HasCredentials: true, Usable: true},
	{ID: "other", Name: "Other Cloud", HasCredentials: false, Usable: false},
}

// fakeCore is a deterministic Core: fixed lists, empty answers elsewhere.
func fakeCore(t *testing.T) *api.Client {
	t.Helper()
	list := func(v any) any { return map[string]any{"data": v} }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = list([]any{})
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
		case strings.HasSuffix(r.URL.Path, "/message"):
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

// newApp builds a headless app with the registry of cmd/bellu buildTUIRegistry
// (fixed directory and version, no terminal dialer) on a fake Core.
func newApp(t *testing.T, sz size) *app.Headless {
	t.Helper()
	client := fakeCore(t)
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
	home.Register(reg, home.New(ctrl, home.Options{
		Version: "0.0.0-test", Path: fixedDir, Scope: scope, ProviderDialog: app.DialogProvider,
	}))
	session.Register(reg, session.Deps{Files: statefiles.NewMemory(), Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: client, Dir: t.TempDir()})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: client,
		ConfigPaths: func() []string { return []string{"/home/u/.config/bellu/bellu.json"} }})
	app.RegisterProviderDialogs(reg, runner, client)
	app.RegisterPanels(reg, app.Panels{Profile: prof})
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: client})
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

// check compares the frame of h with the golden file name.
func check(t *testing.T, h *app.Headless, sz size, name string) {
	t.Helper()
	g := termtest.New(h, sz.w, sz.h).Grid()
	for i, row := range g.Rows() {
		if w := len([]rune(row)); w > sz.w {
			t.Fatalf("%s: row %d is %d cells wide, limit %d", name, i+1, w, sz.w)
		}
	}
	termtest.Golden(t, goldenDir, name, g)
}

func eachSize(t *testing.T, name string, fn func(t *testing.T, sz size) *app.Headless) {
	t.Helper()
	eachSizeIn(t, sizes, name, fn)
}

// homeSizes are the sizes of the home frames: the usual two, a small terminal
// and a wide one.
var homeSizes = []size{{60, 16}, {80, 24}, {120, 40}, {140, 40}}

func eachSizeIn(t *testing.T, list []size, name string, fn func(t *testing.T, sz size) *app.Headless) {
	t.Helper()
	for _, sz := range list {
		sz := sz
		t.Run(sizeName(sz), func(t *testing.T) {
			h := fn(t, sz)
			check(t, h, sz, name+"_"+sizeName(sz))
		})
	}
}

func sizeName(sz size) string {
	return itoa(sz.w) + "x" + itoa(sz.h)
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func openSession(h *app.Headless, msgs ...wire.MessageWithParts) {
	h.SendAll(
		store.SessionCreated{Data: wire.SessionData{Session: sessionInfos[0]}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: session1}},
		store.MessagesLoaded{SessionID: session1, Messages: msgs},
	)
}

func part(id, msg, typ string, data any) wire.Part {
	raw, _ := json.Marshal(data)
	return wire.Part{ID: id, MessageID: msg, SessionID: session1, Type: typ, Data: raw,
		TimeCreated: baseMS - 50000, TimeUpdated: baseMS - 50000}
}

func message(id, role string, seq int64, parts ...wire.Part) wire.MessageWithParts {
	return wire.MessageWithParts{
		Message: wire.Message{ID: id, SessionID: session1, Seq: seq, Role: role, TimeCreated: baseMS - 60000 + seq*1000,
			Agent: "build", ProviderID: "acme", ModelID: "m1"},
		Parts: parts,
	}
}

func text(id, msg, s string) wire.Part { return part(id, msg, "text", map[string]string{"text": s}) }

func toolPart(id, msg, tool, status string, input map[string]any, extra map[string]any) wire.Part {
	d := map[string]any{"tool": tool, "status": status, "input": input}
	for k, v := range extra {
		d[k] = v
	}
	p := part(id, msg, "tool", d)
	p.CallID = "call-" + id
	return p
}

const sampleDiff = "--- a/parser.go\n+++ b/parser.go\n@@ -10,4 +10,5 @@ func parse() {\n \tx := 1\n-\ty := 2\n+\ty := 3\n+\tz := 4\n \treturn x\n"

func TestHome(t *testing.T) {
	eachSizeIn(t, homeSizes, "home", func(t *testing.T, sz size) *app.Headless {
		h := newApp(t, sz)
		h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
		return h
	})
}

// The home footer line with the MCP count and the update notice under the logo.
func TestHomeFooterAndUpdateNotice(t *testing.T) {
	t.Cleanup(func() { app.SetSidebarMCPServers(nil) })
	eachSizeIn(t, homeSizes, "home_notice_mcp", func(t *testing.T, sz size) *app.Headless {
		app.SetSidebarMCPServers([]api.MCPStatus{{Name: "github", Status: "connected"}, {Name: "docs", Status: "connected"}})
		h := newExt21App(t, sz, ext21Opts{init: []func(*store.State){func(st *store.State) {
			st.Update = &store.UpdateBanner{Version: "1.4.0"}
		}}})
		h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
		return h
	})
}

// sessionSizes are the sizes of the session frames: a small terminal, the usual
// two, and a wide one where the sidebar is docked (more than 120 columns).
var sessionSizes = []size{{60, 16}, {80, 24}, {120, 40}, {140, 40}}

func TestSessionRows(t *testing.T) {
	rows := []struct {
		name string
		msgs []wire.MessageWithParts
		more []any
	}{
		{"session_user_assistant", []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Why does the parser drop the last token?")),
			message("m2", "assistant", 2, text("p2", "m2", "The loop stops **one early**. Use `<=` instead:\n\n- check the bound\n- add a test\n\n```go\nfor i := 0; i <= n; i++ {}\n```")),
		}, nil},
		{"session_reasoning", []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Plan the change")),
			message("m2", "assistant", 2,
				part("p2", "m2", "reasoning", map[string]string{"text": "I should look at the loop bound first,\nthen the tokenizer."}),
				text("p3", "m2", "Start with the loop bound.")),
		}, nil},
		{"session_tool_call", []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Open the parser")),
			message("m2", "assistant", 2,
				toolPart("p2", "m2", "read", "completed", map[string]any{"filePath": "parser.go"}, map[string]any{"output": "package parser\n\nfunc parse() {}\n"})),
		}, nil},
		{"session_diff", []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Show the change")),
			message("m2", "assistant", 2, part("p2", "m2", "diff", map[string]string{"patch": sampleDiff})),
		}, nil},
		{"session_error", []wire.MessageWithParts{
			message("m1", "user", 1, text("p1", "m1", "Try again")),
		}, []any{store.SessionError{Data: wire.SessionErrorData{SessionID: session1, ProviderID: "acme", ModelID: "m1",
			Error: json.RawMessage(`{"message":"rate limit exceeded, retry in 30 s"}`)}}}},
	}
	for _, rc := range rows {
		rc := rc
		t.Run(rc.name, func(t *testing.T) {
			eachSizeIn(t, sessionSizes, rc.name, func(t *testing.T, sz size) *app.Headless {
				h := newApp(t, sz)
				openSession(h, rc.msgs...)
				h.SendAll(rc.more...)
				return h
			})
		})
	}
}

func TestToolStates(t *testing.T) {
	for _, status := range []string{"pending", "running", "completed", "error"} {
		status := status
		t.Run(status, func(t *testing.T) {
			eachSize(t, "tools_"+status, func(t *testing.T, sz size) *app.Headless {
				extra := func(out string) map[string]any {
					switch status {
					case "completed":
						return map[string]any{"output": out}
					case "error":
						return map[string]any{"error": "exit status 1: permission denied"}
					}
					return nil
				}
				editExtra := extra("Edit applied")
				if status == "completed" {
					editExtra["metadata"] = map[string]any{"diff": sampleDiff}
				}
				h := newApp(t, sz)
				openSession(h,
					message("m1", "user", 1, text("p1", "m1", "Run the tools")),
					message("m2", "assistant", 2,
						toolPart("t1", "m2", "read", status, map[string]any{"filePath": "parser.go"}, extra("package parser\n")),
						toolPart("t2", "m2", "shell", status, map[string]any{"command": "go test ./...", "description": "Run tests"}, extra("ok  parser 0.2s\n")),
						toolPart("t3", "m2", "edit", status, map[string]any{"filePath": "parser.go", "oldString": "y := 2", "newString": "y := 3"}, editExtra),
						toolPart("t4", "m2", "grep", status, map[string]any{"pattern": "parse", "path": "."}, extra("parser.go:10: func parse()\n")),
					))
				return h
			})
		})
	}
}

func TestDialogs(t *testing.T) {
	kinds := []struct {
		name string
		kind store.DialogKind
	}{
		{"palette", app.DialogPalette}, {"help", app.DialogHelp}, {"sessions", app.DialogSessions},
		{"models", app.DialogModels}, {"agents", app.DialogAgents}, {"themes", app.DialogThemes},
		{"status", app.DialogStatus}, {"message_actions", app.DialogMessageActions},
		{"approvals", app.DialogApprovals}, {"provider", app.DialogProvider}, {"search", app.DialogSearch},
		{"panel_changes", panels.KindChanges}, {"panel_files", panels.KindFiles},
		{"panel_context", panels.KindContext}, {"panel_tasks", panels.KindTasks},
		{"panel_queue", panels.KindQueue}, {"panel_worktrees", panels.KindWorktrees},
		{"panel_schedules", panels.KindSchedules}, {"panel_artifacts", panels.KindArtifacts},
		{"panel_terminal", panels.KindTerminal},
	}
	for _, k := range kinds {
		k := k
		t.Run(k.name, func(t *testing.T) {
			eachSize(t, "dialog_"+k.name, func(t *testing.T, sz size) *app.Headless {
				h := newApp(t, sz)
				openSession(h,
					message("m1", "user", 1, text("p1", "m1", "Why does the parser drop the last token?")),
					message("m2", "assistant", 2, text("p2", "m2", "The loop stops one early.")))
				h.Send(store.SessionDiff{Data: wire.SessionDiffData{SessionID: session1, MessageID: "m2",
					Files: []wire.FileChange{{Path: "parser.go", Status: "modified", Additions: 2, Deletions: 1, Patch: sampleDiff}}}})
				h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: k.kind,
					Args: map[string]string{"session_id": session1, "message_id": "m2"}}})
				return h
			})
		})
	}
}

func TestPages(t *testing.T) {
	for _, p := range []string{app.PageProjects, app.PageCustomize, app.PageSettings,
		app.PageFindings, app.PageBOM, app.PageScanners} {
		p := p
		t.Run(p, func(t *testing.T) {
			eachSize(t, "page_"+p, func(t *testing.T, sz size) *app.Headless {
				h := newApp(t, sz)
				h.Send(store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: p}})
				return h
			})
		})
	}
}
