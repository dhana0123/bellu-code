package home_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

const projectPath = "/work/demo-project"

var t0 = time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

// fakeAPI is the Core: a session list, session creation and prompts.
type fakeAPI struct {
	mu        sync.Mutex
	sessions  []wire.SessionInfo
	listErr   error
	createErr error
	promptErr error
	created   int
	prompts   []string
}

func (f *fakeAPI) AllSessions(context.Context) ([]wire.SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions, f.listErr
}
func (f *fakeAPI) CreateSession(context.Context, api.CreateSession) (wire.SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return wire.SessionInfo{}, f.createErr
	}
	f.created++
	return wire.SessionInfo{ID: fmt.Sprintf("new%d", f.created), ProjectID: "p1", TimeUpdated: t0.UnixMilli()}, nil
}
func (f *fakeAPI) Prompt(_ context.Context, _ string, in wire.PromptRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.promptErr != nil {
		return f.promptErr
	}
	f.prompts = append(f.prompts, in.Text)
	return nil
}
func (f *fakeAPI) Messages(context.Context, string) ([]wire.MessageWithParts, error) { return nil, nil }
func (f *fakeAPI) Permissions(context.Context) ([]wire.PermissionRequest, error)     { return nil, nil }
func (f *fakeAPI) Questions(context.Context) ([]wire.QuestionRequest, error)         { return nil, nil }
func (f *fakeAPI) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fakeAPI) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (f *fakeAPI) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}

func session(i int, title string, age time.Duration) wire.SessionInfo {
	return wire.SessionInfo{ID: fmt.Sprintf("s%02d", i), ProjectID: "p1", Title: title, TimeUpdated: t0.Add(-age).UnixMilli()}
}

func rig(t *testing.T, f *fakeAPI, w, h int) (*app.Headless, *home.View) {
	t.Helper()
	scope := home.Scope{ProjectID: "p1"}
	ctrl := home.NewController(f, scope, func() time.Time { return t0 })
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	ctrl.Register(runner)
	reg := app.NewRegistry()
	v := home.New(ctrl, home.Options{Version: "1.2.3", Path: projectPath, Scope: scope})
	home.Register(reg, v)
	reg.Dialog(home.DialogProvider, func(app.Env, store.DialogState) *app.DialogEntry {
		return &app.DialogEntry{Dialog: dialogs.NewAlert("Provider", "connect")}
	})
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, w, h), v
}

func press(s string) tea.KeyPressMsg {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	var mod tea.KeyMod
	if c.Ctrl {
		mod |= tea.ModCtrl
	}
	if c.Shift {
		mod |= tea.ModShift
	}
	switch c.Key {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: mod}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: mod}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: mod}
	}
	r := []rune(c.Key)[0]
	if mod == 0 {
		return tea.KeyPressMsg{Code: r, Text: c.Key}
	}
	return tea.KeyPressMsg{Code: r, Mod: mod}
}

func typeText(h *app.Headless, s string) {
	for _, r := range s {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plain(rows []string) string { return sgr.ReplaceAllString(strings.Join(rows, "\n"), "") }

func screen(h *app.Headless, w, ht int) []string { return termtest.New(h, w, ht).Grid().Rows() }

func text(h *app.Headless, w, ht int) string { return strings.Join(screen(h, w, ht), "\n") }

func mustContain(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Fatalf("screen lacks %q:\n%s", w, got)
		}
	}
}

func TestHomeShowsLogoPlaceholderFooterAndNoSessionList(t *testing.T) {
	f := &fakeAPI{sessions: []wire.SessionInfo{session(1, "task one", 5*time.Minute)}}
	h, _ := rig(t, f, 80, 24)
	s := text(h, 80, 24)
	mustContain(t, s, "█▀▀▄ █▀▀█ █ █ █  █", "v1.2.3", `Ask anything… "Fix a TODO in the codebase"`, "shift+tab  agents", "ctrl+p  commands")
	for _, no := range []string{"Recent sessions", "task one", projectPath, "Starting session", "Getting started", "ctrl+o"} {
		if strings.Contains(s, no) {
			t.Fatalf("%q shown:\n%s", no, s)
		}
	}
}

func TestShellModePlaceholder(t *testing.T) {
	h, _ := rig(t, &fakeAPI{}, 80, 24)
	typeText(h, "!")
	mustContain(t, text(h, 80, 24), `Run a command… "ls -la"`)
}

func TestUpdateNoticeUnderTheLogo(t *testing.T) {
	_, v := rig(t, &fakeAPI{}, 80, 24)
	st := store.NewState()
	st.Update = &store.UpdateBanner{Version: "v1.4.0"}
	rows := plain(v.Render(app.Env{State: st, Now: t0}, 80, 24))
	mustContain(t, rows, "/update to install v1.4.0")
	st.Update.Installed = true
	got := plain(v.Render(app.Env{State: st, Now: t0}, 80, 24))
	mustContain(t, got, "/exit restart to use v1.4.0")
	lines := strings.Split(got, "\n")
	logo, note := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "▀▀▀▀ ▀▀▀▀ ▀ ▀ ▀▀▀▀") || strings.Contains(l, "█▄▄▄█ █▄▄▄▄") || strings.Contains(l, "bellu code") {
			logo = i
		}
		if strings.Contains(l, "/exit restart") {
			note = i
		}
	}
	if logo < 0 || note <= logo {
		t.Fatalf("notice not under the logo: logo %d notice %d", logo, note)
	}
}

func TestFooterLineThresholdsAndMCPCount(t *testing.T) {
	app.SetSidebarMCPServers([]api.MCPStatus{{Name: "a", Status: "connected"}, {Name: "b", Status: "connected"}, {Name: "c", Status: "disabled"}})
	t.Cleanup(func() { app.SetSidebarMCPServers(nil) })
	_, v := rig(t, &fakeAPI{}, 80, 24)
	env := app.Env{State: store.NewState(), Now: t0}
	mustContain(t, plain(v.Render(env, 80, 24)), "⊙ 2 MCP /mcps", "v1.2.3")
	if got := plain(v.Render(env, 43, 24)); strings.Contains(got, "MCP") || strings.Contains(got, "v1.2.3") {
		t.Fatalf("footer line shown below 44 columns:\n%s", got)
	}
	if got := plain(v.Render(env, 80, 13)); strings.Contains(got, "MCP") || strings.Contains(got, "v1.2.3") {
		t.Fatalf("footer line shown below 14 rows:\n%s", got)
	}
	app.SetSidebarMCPServers([]api.MCPStatus{{Name: "a", Status: "failed"}})
	mustContain(t, plain(v.Render(env, 80, 24)), "⊙ 1 MCP failed")
	out := v.Mouse(env, dialogs.Mouse{X: 3, Y: footerRow(v.Render(env, 80, 24))})
	if len(out.Msgs) != 1 {
		t.Fatalf("click on the MCP count: %+v", out)
	}
	if ra, ok := out.Msgs[0].(app.RunAction); !ok || ra.Action != keys.ActMCPList {
		t.Fatalf("click on the MCP count ran %+v", out.Msgs[0])
	}
}

func footerRow(rows []string) int {
	for i, l := range rows {
		if strings.Contains(plain([]string{l}), "MCP") {
			return i
		}
	}
	return -1
}

func TestShortcutHintsSettingAndWidth(t *testing.T) {
	_, v := rig(t, &fakeAPI{}, 80, 24)
	st := store.NewState()
	if got := plain(v.Render(app.Env{State: st, Now: t0}, 43, 24)); strings.Contains(got, "ctrl+p  commands") {
		t.Fatalf("hints below 44 columns:\n%s", got)
	}
	if got := plain(v.Render(app.Env{State: st, Now: t0}, 44, 24)); !strings.Contains(got, "ctrl+p  commands") {
		t.Fatalf("no hints at 44 columns:\n%s", got)
	}
	st.Prefs.Ext = map[string]any{prefs.KeyShortcutHints: false}
	if got := plain(v.Render(app.Env{State: st, Now: t0}, 80, 24)); strings.Contains(got, "ctrl+p  commands") {
		t.Fatalf("hints with the setting off:\n%s", got)
	}
}

func TestOnboardingHintWithoutProvider(t *testing.T) {
	f := &fakeAPI{}
	_, v := rig(t, f, 80, 24)
	st := store.NewState()
	st.Setup = store.SetupStatus{Known: true, HasProvider: false, NeedsOnboard: true, Notices: []string{"select a project"}}
	env := app.Env{State: st, Now: t0}
	rows := v.Render(env, 80, 24)
	got := plain(rows)
	mustContain(t, got, "Connect provider /connect")
	for _, no := range []string{"No provider is connected", "Getting started", "ctrl+o"} {
		if strings.Contains(got, no) {
			t.Fatalf("%q shown:\n%s", no, got)
		}
	}
	row := -1
	for i, l := range rows {
		if strings.Contains(plain([]string{l}), "Connect provider") {
			row = i
		}
	}
	out := v.Mouse(env, dialogs.Mouse{X: 3, Y: row})
	if len(out.Msgs) != 1 {
		t.Fatalf("mouse outcome = %+v", out)
	}
	if o, ok := out.Msgs[0].(store.DialogOpened); !ok || o.Dialog.Kind != home.DialogProvider {
		t.Fatalf("click opened %+v", out.Msgs[0])
	}
	st.Setup = store.SetupStatus{Known: true, HasProvider: true}
	if got := plain(v.Render(app.Env{State: st, Now: t0}, 80, 24)); strings.Contains(got, "Connect provider") {
		t.Fatalf("hint shown with a provider:\n%s", got)
	}
}

func TestHomeKeepsExactRowsAtSizes(t *testing.T) {
	_, v := rig(t, &fakeAPI{}, 80, 24)
	for _, sz := range [][2]int{{60, 16}, {80, 24}, {140, 40}, {40, 12}, {20, 5}} {
		rows := v.Render(app.Env{State: store.NewState(), Now: t0}, sz[0], sz[1])
		if len(rows) != sz[1] {
			t.Fatalf("%v: %d rows", sz, len(rows))
		}
		mustContain(t, plain(rows), "Ask anything")
	}
}

func TestSubmitCreatesSessionAndSendsFirstPrompt(t *testing.T) {
	f := &fakeAPI{}
	h, v := rig(t, f, 80, 24)
	typeText(h, "fix the bug")
	h.Send(press("enter"))
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "new1" {
		t.Fatalf("route = %+v", r)
	}
	if len(f.prompts) != 1 || f.prompts[0] != "fix the bug" {
		t.Fatalf("prompts = %v", f.prompts)
	}
	h.Send(press("ctrl+g")) // any later message lets the view apply the result
	_ = v.Render(app.Env{State: h.State(), Now: t0}, 80, 24)
	if v.Input().Text() != "" {
		t.Fatalf("input not cleared: %q", v.Input().Text())
	}
}

func TestWhitespaceOnlyPromptCreatesNothing(t *testing.T) {
	f := &fakeAPI{}
	h, _ := rig(t, f, 80, 24)
	typeText(h, "   ")
	h.Send(press("enter"))
	h.Send(press("enter"))
	if f.created != 0 || h.State().Route.Kind != store.RouteHome {
		t.Fatalf("created=%d route=%+v", f.created, h.State().Route)
	}
}

func TestFailureKeepsTextShowsErrorAndRetryReusesSession(t *testing.T) {
	f := &fakeAPI{createErr: errors.New("disk full")}
	h, _ := rig(t, f, 80, 24)
	typeText(h, "build it")
	h.Send(press("enter"))
	s := text(h, 80, 24)
	mustContain(t, s, "  build it", "Could not create the session: disk full")
	if h.State().Route.Kind != store.RouteHome {
		t.Fatal("left home after failure")
	}

	f.mu.Lock()
	f.createErr, f.promptErr = nil, errors.New("rate limited")
	f.mu.Unlock()
	h.Send(press("enter"))
	mustContain(t, text(h, 80, 24), "  build it", "Could not send the first message: rate limited")
	f.mu.Lock()
	f.promptErr = nil
	f.mu.Unlock()
	h.Send(press("enter"))
	if f.created != 1 || len(f.prompts) != 1 || h.State().Route.SessionID != "new1" {
		t.Fatalf("created=%d prompts=%v route=%+v", f.created, f.prompts, h.State().Route)
	}
}

func TestAge(t *testing.T) {
	cases := map[time.Duration]string{0: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 49 * time.Hour: "2d ago", 30 * 24 * time.Hour: "2024-12-02"}
	for d, want := range cases {
		if got := home.Age(t0.Add(-d).UnixMilli(), t0); got != want {
			t.Errorf("Age(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestHomeComposerEditActions(t *testing.T) {
	h, _ := rig(t, &fakeAPI{}, 80, 24)
	has := func(sub string) bool { return strings.Contains(text(h, 80, 24), sub) }
	typeText(h, "alpha beta")
	if !has("alpha beta") {
		t.Fatalf("typed text missing:\n%s", text(h, 80, 24))
	}
	h.Send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}) // kill to line start
	if has("alpha") {
		t.Fatal("ctrl+u kept the text")
	}
	h.Send(tea.KeyPressMsg{Code: 'y', Mod: tea.ModAlt}) // yank
	if !has("alpha beta") {
		t.Fatal("alt+y did not yank")
	}
	h.Send(app.RunAction{Action: keys.ActComposerBufferStart}) // buffer start: palette only
	h.Send(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})        // delete word forward
	if has("alpha") || !has("beta") {
		t.Fatalf("delete word forward:\n%s", text(h, 80, 24))
	}
	h.Send(tea.KeyPressMsg{Code: '-', Mod: tea.ModCtrl}) // undo
	if !has("alpha beta") {
		t.Fatal("undo")
	}
	h.Send(tea.KeyPressMsg{Code: '.', Mod: tea.ModCtrl}) // redo
	if has("alpha") {
		t.Fatal("ctrl+. did not redo")
	}
}

func TestPendingLeaderDimsThePromptText(t *testing.T) {
	h, _ := rig(t, &fakeAPI{}, 80, 30)
	h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if !strings.Contains(h.View(), "\x1b[2m") {
		t.Fatalf("prompt not dimmed while the leader is pending:\n%q", h.View())
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	if strings.Contains(h.View(), "\x1b[2m") {
		t.Fatal("prompt still dimmed after esc")
	}
}
