package golden

// Golden frames of the surfaces of Requirement 22 (task 23.32 to 23.34): the
// Turn_Footer, notice rows, tool image previews and the code-mode Dialog, link
// underlining, math and diagram blocks, the Scrollbar, the Activity_Summary at
// the three verbosity levels, the folded compaction, the sidebar footer and
// its Pane_Handle, the tab strip settings, the Composer_Job_Tabs, the diff
// file menu, the Media_Gallery, the Debug Dialog, the Path_Menu, the
// working-directory menu, the changes Dialog and the Draft_Move progress.
//
// The fake Core, the app builder and the helpers carry the ext23 prefix so
// they do not clash with the helpers of the other golden files. Every time
// in the scenes is fixed: the messages carry times of the headless clock, and
// the Turn_Footer fade and the shimmer end at their final color for rows
// older than 300 ms.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

// ext23Sessions are the sessions of the fake Core. s3 lives in another
// directory, for the `directory` tab scope, and ses_other1 is a session that a
// link can open.
var ext23Sessions = []wire.SessionInfo{
	sessionInfos[0],
	sessionInfos[1],
	{ID: "s3", Title: "Investigate flaky test", ProjectID: "p1", Agent: "build", Directory: "/home/u/proj-wt/fix-lexer",
		TimeCreated: baseMS - 172800000, TimeUpdated: baseMS - 90000000},
	{ID: "ses_other1", Title: "Earlier parser notes", ProjectID: "p1", Agent: "plan", Directory: fixedDir,
		TimeCreated: baseMS - 259200000, TimeUpdated: baseMS - 200000000},
}

// ext23Changed are the files `GET /api/session/s1/diff` reports.
var ext23Changed = []wire.FileChange{
	{Path: "internal/parser/parser.go", Status: "modified", Additions: 12, Deletions: 3, Patch: bigDiff},
	{Path: "internal/parser/lexer.go", Status: "modified", Additions: 4, Deletions: 4,
		Patch: strings.ReplaceAll(bigDiff, "parser.go", "lexer.go")},
	{Path: "docs/NOTES.md", Status: "added", Additions: 20, Deletions: 0,
		Patch: "--- /dev/null\n+++ b/docs/NOTES.md\n@@ -0,0 +1,2 @@\n+# Notes\n+Parser notes.\n"},
}

// ext23Core is a deterministic Core for the Requirement 22 scenes: the lists of
// the base fake plus worktrees, the diff of a git session, background
// subagents, shells and `GET /api/info`.
func ext23Core(t *testing.T) *api.Client {
	t.Helper()
	list := func(v any) any { return map[string]any{"data": v} }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = list([]any{})
		p := r.URL.Path
		switch {
		case p == "/api/session" && r.Method == http.MethodGet:
			out = list(ext23Sessions)
		case strings.HasPrefix(p, "/api/session/") && strings.Count(p, "/") == 3 && r.Method == http.MethodGet:
			for _, si := range ext23Sessions {
				if p == "/api/session/"+si.ID {
					out = si
				}
			}
		case p == "/api/info":
			out = map[string]any{"data": map[string]any{"version": "0.0.0-core"}}
		case p == "/api/model":
			out = list(modelEntries)
		case p == "/api/agent":
			out = list(agentEntries)
		case p == "/api/provider":
			out = list(providerEntries)
		case p == "/api/project":
			out = list([]api.Project{{ID: "p1", Root: fixedDir, Name: "proj", Current: true, Git: true, TimeCreated: baseMS - 1000}})
		case p == "/api/worktree":
			out = list([]api.Worktree{{Directory: fixedDir, Branch: "main", Head: "a1b2c3d"},
				{Directory: "/home/u/proj-wt/fix-lexer", Branch: "fix-lexer", Head: "9f8e7d6"}})
		case p == "/api/session/"+session1+"/diff":
			out = map[string]any{"mode": "git", "files": ext23Changed}
		case p == "/api/session/"+session1+"/background":
			out = list([]api.BackgroundChild{{SessionID: "ses_child1", Agent: "explore"}, {SessionID: "ses_child2", Agent: "review"}})
		case p == "/api/shell":
			out = list([]api.ShellInfo{
				{ID: "sh1", Command: "go test ./...", SessionID: session1, Status: "running", Started: baseMS - 90000},
				{ID: "sh2", Command: "make build", SessionID: "other", Status: "running", Started: baseMS - 90000},
			})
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

// ext23Opts selects the preferences and state a scene runs with.
type ext23Opts struct {
	prefs map[string]any
	init  []func(*store.State)
	// sidebar is the saved width of the docked sidebar (0 for the default).
	sidebar int
}

// newExt23App builds the headless app with the registry of cmd/bellu
// buildTUIRegistry on ext23Core. The global state the scenes touch (the job
// tabs, the sidebar width, the layout store) is reset when the test ends.
func newExt23App(t *testing.T, sz size, o ext23Opts) *app.Headless {
	t.Helper()
	client := ext23Core(t)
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
	files := statefiles.NewMemory()
	if o.sidebar > 0 {
		files.SaveLayout(statefiles.Layout{SidebarWidth: o.sidebar})
	}
	session.Register(reg, session.Deps{Files: files, Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: client, Dir: t.TempDir()})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: client,
		ConfigPaths: func() []string { return []string{"/home/u/.config/bellu/bellu.json"} }})
	app.RegisterProviderDialogs(reg, runner, client)
	app.RegisterShellEffects(runner, app.ShellEffects{})
	app.RegisterExtendedDialogs(reg, runner, app.ExtendedDialogs{API: client, Stash: files, NoColor: func() bool { return false }})
	app.RegisterPanels(reg, app.Panels{Profile: prof})
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: client})
	app.RegisterDialogEffects21(runner, client)
	app.RegisterSidebarMCPEffects(runner, client)
	app.RegisterDiffEffects(runner, client)
	pages.Register(reg, pages.Options{})
	routes.Install(reg)
	app.RegisterPageEffects(runner, client)

	// Every session view reads the worktree list for the sidebar footer into
	// package state, so each scene starts and ends without it.
	panels.ResetJobTabs()
	session.ResetSidebarFooter()
	app.SetSidebarWidth(0)
	t.Cleanup(func() {
		panels.ResetJobTabs()
		session.ResetSidebarFooter()
		app.SetSidebarWidth(0)
		app.SetLayoutStore(nil)
		dialogs.SetPinStore(nil)
	})

	p := prefs.Default()
	p.Ext = map[string]any{}
	for k, v := range o.prefs {
		p.Ext[k] = v
	}
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: p, Init: func(st *store.State) {
		for _, f := range o.init {
			f(st)
		}
	}}, sz.w, sz.h)
	h.SendAll(
		api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Providers: providerEntries, Models: modelEntries},
		store.SessionsLoaded{Sessions: ext23Sessions},
	)
	return h
}

// ext23Msg builds a message with a fixed time; mod adjusts the record.
func ext23Msg(id, role string, seq int64, mod func(*wire.Message), parts ...wire.Part) wire.MessageWithParts {
	m := message(id, role, seq, parts...)
	if mod != nil {
		mod(&m.Message)
	}
	return m
}

// ext23Turn is a finished turn: a user prompt at `seq` and an assistant answer
// that took durSec seconds.
func ext23Turn(n int, prompt, answer string, durSec int64, mod func(*wire.Message)) []wire.MessageWithParts {
	u, a := int64(2*n-1), int64(2*n)
	uid, aid := "u"+itoa(n), "a"+itoa(n)
	user := ext23Msg(uid, "user", u, nil, text("pu"+itoa(n), uid, prompt))
	asst := ext23Msg(aid, "assistant", a, func(m *wire.Message) {
		m.TurnID = "t" + itoa(n)
		m.TimeCreated = user.Message.TimeCreated + 1000
		m.TimeCompleted = user.Message.TimeCreated + durSec*1000
		m.TokensInput, m.TokensOutput = 1800, 640
		if mod != nil {
			mod(m)
		}
	}, text("pa"+itoa(n), aid, answer))
	return []wire.MessageWithParts{user, asst}
}

// ext23Notice is an assistant message that carries a notice.
func ext23Notice(id string, seq int64, source, state, sid, agent, body string) wire.MessageWithParts {
	return ext23Msg(id, "assistant", seq, func(m *wire.Message) {
		m.Notice = &wire.Notice{Source: source, State: state, SessionID: sid}
		m.Agent = agent
	}, text("p"+id, id, body))
}

func ext23Open(h *app.Headless, msgs ...wire.MessageWithParts) { openSession(h, msgs...) }

// ext23Settle draws one more frame. The Scrollbar columns are reserved once the
// Timeline has a layout, which the first frame of a session creates.
func ext23Settle(h *app.Headless, sz size) { h.Send(tea.WindowSizeMsg{Width: sz.w, Height: sz.h}) }

// ext23PNG returns a decodable PNG of w x h pixels as a data address.
func ext23PNG(w, h int, shade uint8) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x*255/max(w-1, 1)) ^ shade, G: uint8(y * 255 / max(h-1, 1)), B: 160, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func ext23Leader(h *app.Headless, r rune) {
	h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
}

// ---------------------------------------------------------------------------
// Timeline and tool rows (task 23.32)

func TestExt23TurnFooter(t *testing.T) {
	two := append(ext23Turn(1, "Fix the parser and add a test.", "Done: the parser now reads the final token.", 42, nil),
		ext23Turn(2, "Now make the lexer faster.", "I started on it but stopped.", 7, func(m *wire.Message) {
			m.Outcome = "aborted"
			m.TokensOutput = 90
		})...)
	for _, level := range []string{"basic", "detailed"} {
		level := level
		t.Run(level, func(t *testing.T) {
			eachSize(t, "ext23_turn_footer_"+level, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyTurnSummary: level}})
				ext23Open(h, two...)
				return h
			})
		})
	}
	t.Run("widths", func(t *testing.T) {
		prof := ext23Profile(t)
		in := timeline.TurnInfo{Agent: "build", Model: "Model One", DurationMs: 42000, TokensIn: 1800, TokensOut: 640,
			Tools: 3, TPS: 15.2, HasTPS: true, Level: prefs.TurnSummaryDetailed, ShowTPS: true}
		for _, sz := range sizes {
			var rows []string
			for _, w := range []int{24, 32, 60, 100} {
				if w > sz.w {
					continue
				}
				rows = append(rows, ext23Plain(w, sz.w)+"│")
				rows = append(rows, timeline.TurnFooter(in, w, prof, 1)...)
				rows = append(rows, "")
			}
			scr21Draw(t, rows, sz, "ext23_turn_footer_widths_"+sizeName(sz))
		}
	})
}

// ext23Plain is a ruler of w cells padded to total columns.
func ext23Plain(w, total int) string { return strings.Repeat("─", w-1) }

func ext23Profile(t *testing.T) theme.Profile {
	t.Helper()
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	return theme.Profile{Mode: theme.Dark, Depth: theme.Truecolor, Theme: th.Theme()}
}

func TestExt23NoticeRows(t *testing.T) {
	eachSize(t, "ext23_notices", func(t *testing.T, sz size) *app.Headless {
		h := newExt23App(t, sz, ext23Opts{})
		msgs := []wire.MessageWithParts{
			ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Run the review and the checks.")),
			ext23Notice("n1", 2, "subagent", "completed", "ses_other1", "review", "Reviewed the parser change"),
			ext23Notice("n2", 3, "subagent", "error", "ses_child2", "", "Could not read the lexer"),
			ext23Notice("n3", 4, "subagent", "cancelled", "ses_child3", "explore", "Search stopped by the user"),
			ext23Notice("n4", 5, "shell", "completed", "", "", "go test ./... -run TestParser -count=1 -race -v"),
			ext23Notice("n5", 6, "codemode", "error", "", "", "script exited with status 2"),
			ext23Notice("n6", 7, "goal", "", "", "", "ship the parser fix today"),
			ext23Notice("n7", 8, "memory", "", "", "", "saved a note about the lexer"),
		}
		ext23Open(h, msgs...)
		return h
	})
}

// ext23ToolMsg is an assistant message with one tool part.
func ext23ToolMsg(id string, seq int64, tool, status string, input, extra map[string]any) wire.MessageWithParts {
	return ext23Msg(id, "assistant", seq, nil, toolPart("t"+id, id, tool, status, input, extra))
}

func TestExt23ToolImagesAndPending(t *testing.T) {
	t.Run("images", func(t *testing.T) {
		eachSize(t, "ext23_tool_images", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			var imgs []map[string]any
			for i := 0; i < 5; i++ {
				imgs = append(imgs, map[string]any{"mime": "image/png", "name": "shot" + itoa(i) + ".png", "data": ext23PNG(24+i*4, 12, uint8(i*40))})
			}
			ext23Open(h,
				ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Take screenshots of the dashboard.")),
				ext23ToolMsg("img5", 2, "screenshot", "completed", map[string]any{"url": "http://localhost:3000"},
					map[string]any{"output": "5 screenshots", "attachments": imgs}),
			)
			return h
		})
	})
	t.Run("no_preview", func(t *testing.T) {
		eachSize(t, "ext23_tool_images_broken", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h,
				ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Show the chart.")),
				ext23ToolMsg("imgbad", 2, "screenshot", "completed", map[string]any{"url": "http://localhost:3000"},
					map[string]any{"output": "1 screenshot", "attachments": []map[string]any{
						{"mime": "image/png", "name": "broken.png", "data": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not an image"))},
					}}),
			)
			return h
		})
	})
	t.Run("image_off", func(t *testing.T) {
		eachSize(t, "ext23_tool_images_off", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyImagePreview: false}})
			ext23Open(h,
				ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Take a screenshot.")),
				ext23ToolMsg("imgoff", 2, "screenshot", "completed", map[string]any{"url": "http://localhost:3000"},
					map[string]any{"output": "1 screenshot", "attachments": []map[string]any{
						{"mime": "image/png", "name": "shot.png", "data": ext23PNG(24, 12, 0)}}}),
			)
			return h
		})
	})
	t.Run("pending", func(t *testing.T) {
		eachSize(t, "ext23_tool_pending", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h,
				ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Deploy the build.")),
				ext23ToolMsg("pend", 2, "bash", "running", map[string]any{"command": "make deploy"}, nil),
			)
			h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "r1", SessionID: session1, Tool: "bash", Target: "make deploy"}})
			return h
		})
	})
}

func TestExt23CodeModeDialog(t *testing.T) {
	code := "const rows = await db.query('select id, name from users');\nconst names = rows.map(r => r.name);\nreturn { count: names.length, names };"
	cases := []struct {
		name string
		args map[string]string
	}{
		{"completed", map[string]string{"code": code, "output": "{\"count\":2,\"names\":[\"ada\",\"lin\"]}", "failed": "0", "status": "completed", "duration_ms": "1840"}},
		{"failed", map[string]string{"code": code, "output": "\x1b[31mTypeError\x1b[0m: db is not defined\n  at line 1", "failed": "1", "status": "error", "duration_ms": "310"}},
		{"streaming", map[string]string{"code": "const rows = await db.qu", "status": "pending", "duration_ms": ""}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			eachSize(t, "ext23_codemode_"+c.name, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{})
				ext23Open(h,
					ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Count the users.")),
					ext23ToolMsg("cmdlg", 2, "codemode", "completed", map[string]any{"code": code}, map[string]any{"output": "{}"}),
				)
				h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindCodeMode, Args: c.args}})
				return h
			})
		})
	}
	t.Run("row", func(t *testing.T) {
		eachSize(t, "ext23_codemode_row", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h,
				ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Count the users.")),
				ext23ToolMsg("cmrow", 2, "codemode", "completed", map[string]any{"code": code}, map[string]any{"output": "{\"count\":2}"}),
			)
			return h
		})
	})
}

func TestExt23LinksMathDiagrams(t *testing.T) {
	scene := func(name, answer string, p map[string]any) {
		t.Run(name, func(t *testing.T) {
			eachSize(t, "ext23_"+name, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{prefs: p})
				ext23Open(h, ext23Turn(1, "Show me.", answer, 5, nil)...)
				return h
			})
		})
	}
	scene("links", "The fix is documented at https://example.com/docs/parser?id=7, and the earlier discussion is in ses_other1.\n"+
		"Unknown ses_missing9 stays plain, and `https://example.com/code` inside code stays plain.", nil)
	scene("math_inline", "The loop runs $\\sum_{i=1}^{n} x_i \\le \\frac{a}{b}$ times, with \\(\\alpha \\times \\sqrt{x} \\ne \\infty\\) work and "+
		"a matrix $\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}$ of costs.", nil)
	scene("math_inline_source", "The loop runs $\\sum_{i=1}^{n} x_i \\le \\frac{a}{b}$ times.", map[string]any{prefs.KeyMarkdownSource: true})
	scene("math_block", "The bound:\n\n```latex\n\\int_0^1 \\frac{x^2}{\\sqrt{1+y}} dx \\le \\pi\n```\n\nand\n\n$$\n\\frac{a}{b} + \\alpha_1\n$$\n\nThat is all.", nil)
	scene("math_fallback", "A broken one:\n\n```latex\n\\frac{a}{\n```\n\nand an unclosed inline $\\frac{x$ stays text.", nil)
	scene("diagram_flow", "The pipeline:\n\n```mermaid\nflowchart LR\n  A[Read] --> B[Parse]\n  B --> C[Check]\n```\n\nDone.", nil)
	scene("diagram_flow_td", "The pipeline:\n\n```mermaid\ngraph TD\n  A[Read] --> B{Valid}\n  B --> C[Emit]\n```\n\nDone.", nil)
	scene("diagram_seq", "The calls:\n\n```mermaid\nsequenceDiagram\n  participant U as User\n  participant C as Core\n  U->>C: prompt\n  C-->>U: answer\n```\n\nDone.", nil)
	scene("diagram_fallback", "Unsupported:\n\n```mermaid\npie title Pets\n  \"Dogs\" : 3\n  \"Cats\" : 2\n```\n\nDone.", nil)
}

// ---------------------------------------------------------------------------
// Session view (task 23.33)

// ext23Many is n short messages, alternating user and assistant.
func ext23Many(n int) []wire.MessageWithParts {
	var out []wire.MessageWithParts
	for i := 1; i <= n; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		id := "mm" + itoa(i)
		out = append(out, ext23Msg(id, role, int64(i), nil, text("p"+id, id, "Message number "+itoa(i)+" of the long conversation.")))
	}
	return out
}

func TestExt23Scrollbar(t *testing.T) {
	t.Run("bottom", func(t *testing.T) {
		eachSize(t, "ext23_scrollbar_bottom", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyScrollbar: true}})
			ext23Open(h, ext23Many(60)...)
			ext23Settle(h, sz)
			return h
		})
	})
	t.Run("scrolled", func(t *testing.T) {
		eachSize(t, "ext23_scrollbar_scrolled", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyScrollbar: true}})
			ext23Open(h, ext23Many(60)...)
			ext23Settle(h, sz)
			h.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
			h.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
			return h
		})
	})
	t.Run("fits", func(t *testing.T) {
		eachSize(t, "ext23_scrollbar_fits", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyScrollbar: true}})
			ext23Open(h, ext23Many(2)...)
			ext23Settle(h, sz)
			return h
		})
	})
}

// ext23Work is a user prompt and an assistant message with reasoning, tool
// runs of every kind of the Activity_Summary and a final answer.
func ext23Work() []wire.MessageWithParts {
	tool := func(id, tool string, input map[string]any) wire.Part {
		return toolPart(id, "a1", tool, "completed", input, map[string]any{"output": "ok"})
	}
	return []wire.MessageWithParts{
		ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Find why the parser drops the last token and fix it.")),
		ext23Msg("a1", "assistant", 2, func(m *wire.Message) {
			m.TurnID = "t1"
			m.TimeCompleted = m.TimeCreated + 20000
			m.TokensOutput = 300
		},
			part("r1", "a1", "reasoning", map[string]string{"text": "The loop bound looks off by one."}),
			tool("w1", "bash", map[string]any{"command": "go test ./internal/parser"}),
			tool("w2", "grep", map[string]any{"pattern": "lastToken", "path": "internal"}),
			tool("w3", "read", map[string]any{"filePath": "internal/parser/parser.go"}),
			tool("w4", "edit", map[string]any{"filePath": "internal/parser/parser.go", "oldString": "i < n-1", "newString": "i < n"}),
			text("pf", "a1", "Fixed: the loop now reads the final token."),
		),
	}
}

func TestExt23Verbosity(t *testing.T) {
	for _, level := range []string{"low", "medium", "high"} {
		level := level
		t.Run(level, func(t *testing.T) {
			eachSize(t, "ext23_verbosity_"+level, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyVerbosity: level}})
				ext23Open(h, ext23Work()...)
				return h
			})
		})
	}
	t.Run("low_expanded", func(t *testing.T) {
		eachSize(t, "ext23_verbosity_low_expanded", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{prefs: map[string]any{prefs.KeyVerbosity: "low"}})
			ext23Open(h, ext23Work()...)
			h.Send(app.RunAction{Action: keys.ActToggleActivity})
			return h
		})
	})
}

func TestExt23CompactionFold(t *testing.T) {
	msgs := func() []wire.MessageWithParts {
		return []wire.MessageWithParts{
			ext23Msg("u1", "user", 1, nil, text("pu1", "u1", "Continue with the lexer.")),
			ext23Msg("a1", "assistant", 2, nil, part("cp1", "a1", "compaction", map[string]string{
				"summary": "The parser now reads the final token. The lexer still needs a faster scan loop, and the tests for both are in internal/parser."})),
			ext23Msg("a2", "assistant", 3, nil, text("pa2", "a2", "Picking up with the lexer scan loop.")),
		}
	}
	t.Run("unfolded", func(t *testing.T) {
		eachSize(t, "ext23_compaction_unfolded", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, msgs()...)
			return h
		})
	})
	t.Run("folded", func(t *testing.T) {
		eachSize(t, "ext23_compaction_folded", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, msgs()...)
			h.Send(app.RunAction{Action: keys.ActToggleCompaction})
			return h
		})
	})
}

// ext23HandleX is the screen column of the Pane_Handle of the docked sidebar.
func ext23HandleX(h *app.Headless, w int) int { return app.SidebarWidthFor(w) }

func TestExt23SidebarFooterAndHandle(t *testing.T) {
	open := func(t *testing.T, sz size, width int) *app.Headless {
		h := newExt23App(t, sz, ext23Opts{sidebar: width})
		ext23Open(h, chatMessages()...)
		ext23Leader(h, 'b')
		// The sections keep their data in package state that earlier scenes
		// may have filled, so each scene sets it.
		app.SetSidebarMCPServers(nil)
		t.Cleanup(func() { app.SetSidebarMCPServers(nil) })
		h.SendAll(
			app.SidebarProjectsLoaded{Projects: []api.Project{{ID: "p1", Name: "proj", Current: true}}},
			app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: ext23Sessions[:3]},
		)
		// A pointer left over the handle or a drag under way would colour the
		// handle of the scenes that follow.
		t.Cleanup(func() {
			h.Send(tea.MouseReleaseMsg{X: 0, Y: 0, Button: tea.MouseLeft})
			h.Send(tea.MouseMotionMsg{X: 0, Y: 0})
		})
		return h
	}
	t.Run("default_width", func(t *testing.T) {
		eachSize(t, "ext23_sidebar_default", func(t *testing.T, sz size) *app.Headless { return open(t, sz, 0) })
	})
	t.Run("wide", func(t *testing.T) {
		eachSize(t, "ext23_sidebar_wide", func(t *testing.T, sz size) *app.Headless { return open(t, sz, 46) })
	})
	t.Run("hover", func(t *testing.T) {
		eachSize(t, "ext23_sidebar_handle_hover", func(t *testing.T, sz size) *app.Headless {
			h := open(t, sz, 0)
			if x := ext23HandleX(h, sz.w); x > 0 {
				h.Send(tea.MouseMotionMsg{X: x, Y: 6})
			}
			return h
		})
	})
	t.Run("dragging", func(t *testing.T) {
		eachSize(t, "ext23_sidebar_handle_drag", func(t *testing.T, sz size) *app.Headless {
			h := open(t, sz, 0)
			if x := ext23HandleX(h, sz.w); x > 0 {
				h.Send(tea.MouseClickMsg{X: x, Y: 6, Button: tea.MouseLeft})
				h.Send(tea.MouseMotionMsg{X: x + 8, Y: 6, Button: tea.MouseLeft})
			}
			return h
		})
	})
}

func TestExt23TabStripModes(t *testing.T) {
	cases := []struct {
		name  string
		p     map[string]any
		ids   []string
		marks bool
	}{
		{"auto_one", nil, []string{"s1"}, false},
		{"on_one", map[string]any{prefs.KeyTabsMode: "on"}, []string{"s1"}, false},
		{"off_three", map[string]any{prefs.KeyTabsMode: "off"}, []string{"s1", "s2", "s3"}, false},
		{"scope_directory", nil, []string{"s1", "s3", "s2"}, false},
		{"scope_all", map[string]any{prefs.KeyTabsScope: "all"}, []string{"s1", "s3", "s2"}, false},
		{"status", nil, []string{"s1", "s2", "s3"}, true},
		{"numbers", map[string]any{prefs.KeyTabsIndicators: "numbers"}, []string{"s1", "s2", "s3"}, true},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			eachSize(t, "ext23_tabs_"+c.name, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{prefs: c.p})
				ext23Open(h, chatMessages()...)
				for _, id := range c.ids[1:] {
					h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}})
				}
				h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: c.ids[0]}})
				if c.marks {
					// Background sessions: s2 failed, s3 went idle.
					h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: "s2"}})
					h.Send(store.SessionIdle{Data: wire.SessionIdleData{SessionID: "s3"}})
				}
				return h
			})
		})
	}
}

func TestExt23ComposerJobTabs(t *testing.T) {
	eachSize(t, "ext23_job_tabs", func(t *testing.T, sz size) *app.Headless {
		h := newExt23App(t, sz, ext23Opts{})
		ext23Open(h, chatMessages()...)
		h.Send(app.RunAction{Action: keys.ActJobsShow})
		return h
	})
	eachSize(t, "ext23_job_tabs_shells", func(t *testing.T, sz size) *app.Headless {
		h := newExt23App(t, sz, ext23Opts{})
		ext23Open(h, chatMessages()...)
		h.Send(app.RunAction{Action: keys.ActJobsShow})
		h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
		return h
	})
}

// ---------------------------------------------------------------------------
// Dialogs (task 23.34) and the diff file menu (task 23.35)

func TestExt23DiffFileMenu(t *testing.T) {
	eachSize(t, "ext23_diff_menu", func(t *testing.T, sz size) *app.Headless {
		saved := timeline.Marks
		timeline.Marks = timeline.NewReviewMarks()
		t.Cleanup(func() { timeline.Marks = saved })
		h := newExt23App(t, sz, ext23Opts{})
		ext23Open(h, chatMessages()...)
		h.Send(app.RunAction{Action: keys.ActDiffOpen})
		h.Send(app.RunAction{Action: keys.ActDiffMenu}) // palette only, no default chord
		return h
	})
}

// ext23MediaPart is an attachment or file part of a message.
func ext23MediaPart(id, msg, typ string, data map[string]string) wire.Part {
	return part(id, msg, typ, data)
}

func TestExt23MediaGallery(t *testing.T) {
	raw := func(w, h int, shade uint8) string {
		_, b64, _ := strings.Cut(ext23PNG(w, h, shade), ",")
		return b64
	}
	msgs := func() []wire.MessageWithParts {
		return []wire.MessageWithParts{
			ext23Msg("u1", "user", 1, nil,
				text("pu1", "u1", "Compare these two shots and the spec."),
				ext23MediaPart("g1", "u1", "attachment", map[string]string{"mime": "image/png", "name": "before.png", "data": raw(64, 32, 0)}),
				ext23MediaPart("g2", "u1", "attachment", map[string]string{"mime": "image/png", "name": "after.png", "data": raw(48, 48, 90)}),
				ext23MediaPart("g3", "u1", "file", map[string]string{"mime": "application/pdf", "filename": "spec.pdf"}),
				ext23MediaPart("g4", "u1", "attachment", map[string]string{"mime": "image/png", "name": "corrupt.png",
					"data": base64.StdEncoding.EncodeToString([]byte("not an image"))}),
			),
		}
	}
	for i, name := range []string{"first", "pdf", "corrupt"} {
		i, name := i, name
		t.Run(name, func(t *testing.T) {
			eachSize(t, "ext23_gallery_"+name, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{})
				ext23Open(h, msgs()...)
				h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindGallery, Args: map[string]string{"session_id": session1}}})
				for n := 0; n < []int{0, 2, 3}[i]; n++ {
					h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
				}
				return h
			})
		})
	}
	t.Run("via_action", func(t *testing.T) {
		eachSize(t, "ext23_gallery_action", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, msgs()...)
			h.Send(app.RunAction{Action: keys.ActViewMedia})
			h.Send(tea.KeyPressMsg{Code: tea.KeyLeft}) // wraps to the last item
			return h
		})
	})
}

func TestExt23DebugDialog(t *testing.T) {
	args := map[string]string{
		"tui_version": "0.0.0-test", "core_version": "0.0.0-core", "time": "2025-01-01 12:00:00 UTC",
		"os": "linux", "arch": "amd64", "terminal": "xterm-256color", "color_depth": "truecolor", "size": "80x24",
		"session": session1, "model": "acme/m1",
		"request": "POST /api/session/s1/message 502 token=sk-live-1234567890abcdef",
	}
	t.Run("full", func(t *testing.T) {
		eachSize(t, "ext23_debug", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			a := map[string]string{}
			for k, v := range args {
				a[k] = v
			}
			a["size"] = itoa(sz.w) + "x" + itoa(sz.h)
			h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindDebug, Args: a}})
			return h
		})
	})
	t.Run("core_unavailable", func(t *testing.T) {
		eachSize(t, "ext23_debug_nocore", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindDebug, Args: map[string]string{
				"tui_version": "0.0.0-test", "os": "linux", "arch": "amd64", "terminal": "xterm-256color",
				"color_depth": "256", "size": itoa(sz.w) + "x" + itoa(sz.h)}}})
			return h
		})
	})
}

// ext23FakeOpener puts an `xdg-open` (or the opener of the platform) on PATH
// and clears the SSH variables, so the Path_Menu offers `Reveal folder`.
func ext23FakeOpener(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the opener fake is a shell script")
	}
	dir := t.TempDir()
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
}

func TestExt23PathMenu(t *testing.T) {
	open := func(h *app.Headless, path string) {
		h.Send(store.DialogOpened{Dialog: dialogs.PathMenuState(path)})
	}
	t.Run("copy_only", func(t *testing.T) {
		eachSize(t, "ext23_path_menu_copy", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			open(h, "/home/u/proj-missing") // not an existing folder: no Reveal folder
			return h
		})
	})
	t.Run("with_reveal", func(t *testing.T) {
		ext23FakeOpener(t)
		dir := t.TempDir()
		eachSize(t, "ext23_path_menu_reveal", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			open(h, dir)
			return h
		})
	})
}

func TestExt23WorkingDirectoryMenu(t *testing.T) {
	t.Run("menu", func(t *testing.T) {
		eachSize(t, "ext23_workdir_menu", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			h.Send(app.RunAction{Action: keys.ActWorkingDirectory})
			return h
		})
	})
	t.Run("move_list", func(t *testing.T) {
		eachSize(t, "ext23_workdir_move", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			h.Send(app.RunAction{Action: keys.ActWorkingDirectory})
			h.Send(tea.KeyPressMsg{Code: tea.KeyDown})
			h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
			return h
		})
	})
}

func TestExt23ChangesDialogAndDraftMove(t *testing.T) {
	files, _ := json.Marshal([]dialogs.WsFile{
		{Path: "internal/parser/parser.go", Status: "modified", Additions: 12, Deletions: 3},
		{Path: "internal/parser/lexer.go", Status: "modified", Additions: 4, Deletions: 4},
		{Path: "docs/NOTES.md", Status: "added", Additions: 20},
		{Path: "old/tokens.go", Status: "deleted", Deletions: 41},
	})
	t.Run("session", func(t *testing.T) {
		eachSize(t, "ext23_changes_dialog", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindWsChanges, Args: map[string]string{
				"op": dialogs.WsOpSession, "session_id": session1, "directory": "/home/u/proj-wt/fix-lexer", "files": string(files)}}})
			return h
		})
	})
	t.Run("name", func(t *testing.T) {
		eachSize(t, "ext23_move_draft_name", func(t *testing.T, sz size) *app.Headless {
			h := newExt23App(t, sz, ext23Opts{})
			ext23Open(h, chatMessages()...)
			h.Send(app.RunAction{Action: keys.ActMoveDraft})
			typeText(h, "fix-lexer")
			return h
		})
	})
	for _, stage := range []string{dialogs.WsStageCreating, dialogs.WsStageMoving} {
		stage := stage
		name := "creating"
		if stage == dialogs.WsStageMoving {
			name = "moving"
		}
		t.Run("progress_"+name, func(t *testing.T) {
			eachSize(t, "ext23_move_draft_"+name, func(t *testing.T, sz size) *app.Headless {
				h := newExt23App(t, sz, ext23Opts{})
				ext23Open(h, chatMessages()...)
				typeText(h, "keep this draft")
				h.Send(dialogs.WsDraftProgress{SessionID: session1, Stage: stage})
				t.Cleanup(func() { h.Send(dialogs.WsDraftProgress{SessionID: session1}) })
				return h
			})
		})
	}
}
