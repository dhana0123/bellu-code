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

func TestHomeShowsLogoPathVersionAndRecentSessions(t *testing.T) {
	f := &fakeAPI{}
	for i := 0; i < 12; i++ {
		f.sessions = append(f.sessions, session(i, fmt.Sprintf("task %d", i), time.Duration(i+1)*5*time.Minute))
	}
	f.sessions = append(f.sessions, wire.SessionInfo{ID: "other", ProjectID: "p2", Title: "other project", TimeUpdated: t0.UnixMilli()})
	h, _ := rig(t, f, 80, 30)
	s := text(h, 80, 30)
	mustContain(t, s, "bellu code", projectPath, "v1.2.3", "Ask anything", "Recent sessions", "task 0", "5m ago", "task 9", "50m ago")
	if strings.Contains(s, "task 10") || strings.Contains(s, "other project") {
		t.Fatalf("more than 10 sessions or other project listed:\n%s", s)
	}
	if strings.Index(s, "task 0") > strings.Index(s, "task 9") {
		t.Fatal("sessions not newest first")
	}
}

func TestLongTitleIsTruncatedWithEllipsis(t *testing.T) {
	f := &fakeAPI{sessions: []wire.SessionInfo{session(1, strings.Repeat("very long title ", 12), time.Hour)}}
	h, _ := rig(t, f, 60, 20)
	s := text(h, 60, 20)
	mustContain(t, s, "…", "1h ago")
}

func TestEmptyAndErrorStatesWithRetry(t *testing.T) {
	f := &fakeAPI{}
	h, _ := rig(t, f, 80, 24)
	mustContain(t, text(h, 80, 24), "No sessions yet", "Ask anything")

	f2 := &fakeAPI{listErr: errors.New("core unreachable")}
	h, _ = rig(t, f2, 80, 24)
	s := text(h, 80, 24)
	mustContain(t, s, "Could not load sessions", "core unreachable", "ctrl+r")
	typeText(h, "hi") // the composer stays usable
	mustContain(t, text(h, 80, 24), "> hi")

	f2.mu.Lock()
	f2.listErr, f2.sessions = nil, []wire.SessionInfo{session(1, "recovered", time.Minute)}
	f2.mu.Unlock()
	h.Send(press("ctrl+r"))
	mustContain(t, text(h, 80, 24), "recovered", "1m ago")
}

func TestSelectionDoesNotWrapAndEnterOpens(t *testing.T) {
	f := &fakeAPI{sessions: []wire.SessionInfo{session(1, "alpha", time.Minute), session(2, "beta", 2*time.Minute), session(3, "gamma", 3*time.Minute)}}
	h, _ := rig(t, f, 80, 24)
	h.Send(press("up")) // nothing selected: stays
	h.SendAll(press("down"), press("down"), press("down"), press("down"), press("down"))
	s := text(h, 80, 24)
	mustContain(t, s, "> gamma")
	h.Send(press("up"))
	mustContain(t, text(h, 80, 24), "> beta")
	for i := 0; i < 5; i++ {
		h.Send(press("up"))
	}
	mustContain(t, text(h, 80, 24), "> alpha")
	h.SendAll(press("down"), press("enter"))
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s02" {
		t.Fatalf("route = %+v", r)
	}
}

func TestSelectionStaysVisibleInShortList(t *testing.T) {
	f := &fakeAPI{}
	var infos []wire.SessionInfo
	for i := 0; i < 10; i++ {
		infos = append(infos, session(i, fmt.Sprintf("item%d", i), time.Duration(i+1)*time.Minute))
	}
	f.sessions = infos
	_, v := rig(t, f, 60, 16)
	st, _ := store.Reduce(store.NewState(), store.SessionsLoaded{Sessions: infos})
	env := app.Env{State: st, Now: t0}
	for i := 0; i < 20; i++ {
		v.Action(env, keys.ActHistoryNext)
		rows := v.Render(env, 40, 11)
		if len(rows) != 11 {
			t.Fatalf("%d rows", len(rows))
		}
		all := plain(rows)
		want := fmt.Sprintf("> item%d", min(i, 9))
		mustContain(t, all, want, "v1.2.3", "Ask anything")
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
	mustContain(t, s, "> build it", "Could not create the session: disk full")
	if h.State().Route.Kind != store.RouteHome {
		t.Fatal("left home after failure")
	}

	f.mu.Lock()
	f.createErr, f.promptErr = nil, errors.New("rate limited")
	f.mu.Unlock()
	h.Send(press("enter"))
	mustContain(t, text(h, 80, 24), "> build it", "Could not send the first message: rate limited")
	f.mu.Lock()
	f.promptErr = nil
	f.mu.Unlock()
	h.Send(press("enter"))
	if f.created != 1 || len(f.prompts) != 1 || h.State().Route.SessionID != "new1" {
		t.Fatalf("created=%d prompts=%v route=%+v", f.created, f.prompts, h.State().Route)
	}
}

func TestProviderNoticeAndSetupStatus(t *testing.T) {
	f := &fakeAPI{}
	_, v := rig(t, f, 80, 24)
	st := store.NewState()
	st.Setup = store.SetupStatus{Known: true, HasProvider: false, NeedsOnboard: true, Notices: []string{"select a project"}}
	env := app.Env{State: st, Now: t0}
	got := plain(v.Render(env, 80, 24))
	mustContain(t, got, "No provider is connected", "ctrl+o", "Getting started: connect a provider; select a project")
	out := v.Key(env, dialogs.Key{Chord: keys.Chord{Key: "o", Ctrl: true}})
	opened, ok := out.Msgs[0].(store.DialogOpened)
	if !ok || opened.Dialog.Kind != home.DialogProvider {
		t.Fatalf("outcome = %+v", out)
	}
	// A click on the notice row runs the same action.
	var row int
	for i, l := range v.Render(env, 80, 24) {
		if strings.Contains(plain([]string{l}), "No provider") {
			row = i
		}
	}
	if m := v.Mouse(env, dialogs.Mouse{Y: row}); len(m.Msgs) != 1 {
		t.Fatalf("mouse outcome = %+v", m)
	}

	st.Setup = store.SetupStatus{Known: true, HasProvider: true, NeedsOnboard: false}
	got = plain(v.Render(app.Env{State: st, Now: t0}, 80, 24))
	if strings.Contains(got, "No provider") || strings.Contains(got, "Getting started") {
		t.Fatalf("notices still shown:\n%s", got)
	}
}

func TestProviderActionOpensDialogThroughRoot(t *testing.T) {
	f := &fakeAPI{}
	h, v := rig(t, f, 80, 24)
	// Without setup data no notice shows and the view's notice action does
	// nothing. At the root ctrl+o is now the global open-recent chord, so the
	// view key runs directly.
	out := v.Key(app.Env{State: h.State(), Now: t0}, dialogs.Key{Chord: keys.Chord{Key: "o", Ctrl: true}})
	if len(out.Msgs) != 0 || len(h.State().Dialogs) != 0 {
		t.Fatalf("dialog opened without a notice: %+v", out)
	}
}

func TestMinimumSizeKeepsComposerAndVersion(t *testing.T) {
	f := &fakeAPI{sessions: []wire.SessionInfo{session(1, "alpha", time.Minute)}}
	for _, sz := range [][2]int{{40, 12}, {60, 16}, {100, 40}} {
		h, v := rig(t, f, sz[0], sz[1])
		st := store.NewState()
		st.Setup = store.SetupStatus{Known: true, NeedsOnboard: true}
		rows := v.Render(app.Env{State: st, Now: t0}, sz[0], sz[1]-1)
		if len(rows) != sz[1]-1 {
			t.Fatalf("%v: %d rows", sz, len(rows))
		}
		all := plain(rows)
		mustContain(t, all, "Ask anything", "v1.2.3")
		if !strings.Contains(plain(rows[len(rows)-1:]), "v1.2.3") {
			t.Fatalf("%v: version not on the last row: %q", sz, rows[len(rows)-1])
		}
		if sz[0] >= 60 {
			mustContain(t, text(h, sz[0], sz[1]), "Ask anything", "v1.2.3")
		}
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
