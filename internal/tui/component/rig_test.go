package component

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// request is one call the fake Core received.
type request struct {
	Method string
	Path   string
	Query  string
	Body   string
}

// fakeCore is an in-memory Core. Answers are JSON in the shapes of the real
// Core; fail makes a route answer with an error.
type fakeCore struct {
	mu       sync.Mutex
	reqs     []request
	fail     map[string]string // "METHOD /path/pattern" -> "status message"
	sessions []wire.SessionInfo
	messages map[string][]wire.MessageWithParts
	commands []api.CommandInfo
	agents   []wire.AgentEntry
	models   []wire.ModelEntry
	files    []string
	srv      *httptest.Server
}

func newFakeCore(t *testing.T) *fakeCore {
	t.Helper()
	c := &fakeCore{fail: map[string]string{}, messages: map[string][]wire.MessageWithParts{}}
	c.sessions = []wire.SessionInfo{
		{ID: "s1", Title: "Work", ProjectID: "p1", Agent: "build", Directory: "/home/u/proj", TimeUpdated: 3,
			Model: &wire.ModelRef{ProviderID: "pr", ModelID: "m1"}},
		{ID: "s2", Title: "Other", ProjectID: "p1", TimeUpdated: 2},
	}
	c.agents = []wire.AgentEntry{
		{Name: "build", Mode: "primary"}, {Name: "plan", Mode: "primary"}, {Name: "explore", Mode: "subagent"},
	}
	c.commands = []api.CommandInfo{
		{Name: "init", Description: "Create AGENTS.md", Source: "builtin"},
		{Name: "review", Description: "Review the changes", Source: "skill"},
		{Name: "compact", Description: "Compact the session", Source: "builtin"},
	}
	c.models = []wire.ModelEntry{
		{ProviderID: "pr", ModelID: "m1", Name: "Model One", ContextLimit: 1000, Efforts: []string{"low", "medium", "high"}},
		{ProviderID: "pr", ModelID: "m2", Name: "Model Two", ContextLimit: 1000, Efforts: []string{"low", "medium"}},
		{ProviderID: "pr", ModelID: "m3", Name: "Model Three", ContextLimit: 1000},
	}
	c.files = []string{"main.go", "internal/main_test.go", "README.md"}
	c.srv = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *fakeCore) record(r *http.Request) request {
	body, _ := io.ReadAll(r.Body)
	rq := request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(body)}
	c.mu.Lock()
	c.reqs = append(c.reqs, rq)
	c.mu.Unlock()
	return rq
}

// calls returns the recorded requests whose "METHOD path" ends with suffix.
func (c *fakeCore) calls(method, suffix string) []request {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []request
	for _, r := range c.reqs {
		if r.Method == method && strings.HasSuffix(r.Path, suffix) {
			out = append(out, r)
		}
	}
	return out
}

func (c *fakeCore) failWith(method, suffix string, status int, msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fail[method+" "+suffix] = http.StatusText(status) + "|" + msg + "|" + itoa(status)
}

func (c *fakeCore) clearFail() {
	c.mu.Lock()
	c.fail = map[string]string{}
	c.mu.Unlock()
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (c *fakeCore) failure(r *http.Request) (int, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.fail {
		method, suffix, _ := strings.Cut(k, " ")
		if r.Method == method && strings.HasSuffix(r.URL.Path, suffix) {
			parts := strings.SplitN(v, "|", 3)
			var st int
			_ = json.Unmarshal([]byte(parts[2]), &st)
			return st, parts[1], true
		}
	}
	return 0, "", false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func list[T any](items []T) wire.List[T] {
	if items == nil {
		items = []T{}
	}
	return wire.List[T]{Data: items}
}

func (c *fakeCore) serve(w http.ResponseWriter, r *http.Request) {
	c.record(r)
	if st, msg, ok := c.failure(r); ok {
		writeJSON(w, st, wire.ErrorBody{Error: wire.ErrorDetail{Code: "rejected", Message: msg}})
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api/")
	switch {
	case p == "info":
		writeJSON(w, 200, wire.Info{Version: "9.9.9"})
	case p == "session" && r.Method == "GET":
		writeJSON(w, 200, list(c.sessions))
	case strings.HasPrefix(p, "session/") && strings.HasSuffix(p, "/message"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "session/"), "/message")
		writeJSON(w, 200, list(c.messages[id]))
	case strings.HasPrefix(p, "session/") && strings.HasSuffix(p, "/find"):
		var q []string
		for _, f := range c.files {
			if strings.Contains(f, r.URL.Query().Get("query")) {
				q = append(q, f)
			}
		}
		writeJSON(w, 200, map[string]any{"paths": q})
	case strings.HasPrefix(p, "session/") && strings.HasSuffix(p, "/upload"):
		var in struct{ Name, Mime string }
		_ = json.Unmarshal([]byte(c.lastBody()), &in)
		writeJSON(w, 200, api.Attachment{ID: "up1", Kind: "file", Mime: in.Mime, Name: in.Name, Size: 3})
	case strings.HasPrefix(p, "session/") && (strings.HasSuffix(p, "/prompt") || strings.HasSuffix(p, "/command") || strings.HasSuffix(p, "/shell")):
		writeJSON(w, 202, wire.PromptAccepted{})
	case strings.HasPrefix(p, "session/") && r.Method == "GET":
		id := strings.TrimPrefix(p, "session/")
		for _, s := range c.sessions {
			if s.ID == id {
				writeJSON(w, 200, s)
				return
			}
		}
		writeJSON(w, 404, wire.ErrorBody{Error: wire.ErrorDetail{Code: "not_found", Message: "no such session"}})
	case p == "command":
		writeJSON(w, 200, list(c.commands))
	case p == "agent":
		writeJSON(w, 200, list(c.agents))
	case p == "model":
		writeJSON(w, 200, list(c.models))
	case p == "provider":
		writeJSON(w, 200, list([]wire.ProviderEntry{{ID: "pr", Name: "Provider", HasCredentials: true, Usable: true}}))
	case p == "config":
		writeJSON(w, 200, map[string]any{})
	case p == "permission/request", p == "question":
		writeJSON(w, 200, list([]wire.PermissionRequest(nil)))
	default:
		writeJSON(w, 404, wire.ErrorBody{Error: wire.ErrorDetail{Code: "not_found", Message: "no route " + p}})
	}
}

func (c *fakeCore) lastBody() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reqs[len(c.reqs)-1].Body
}

// fakeClock is the Composer's debounce clock. Timers fire at once and the
// delays asked for are recorded.
type fakeClock struct {
	mu     sync.Mutex
	delays []time.Duration
}

func (f *fakeClock) AfterFunc(d time.Duration, fn func()) func() bool {
	f.mu.Lock()
	f.delays = append(f.delays, d)
	f.mu.Unlock()
	go fn()
	return func() bool { return false }
}

func (f *fakeClock) seen() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.delays...)
}

// rigOpts adjust a rig.
type rigOpts struct {
	route  store.Route
	prefs  func(*prefs.Prefs)
	init   func(*store.State)
	prompt string
	editor func(string) (string, error)
	getenv func(string) string
}

// rig is the TUI against the fake Core.
type rig struct {
	t      *testing.T
	core   *fakeCore
	h      *app.Headless
	files  *statefiles.Store
	clock  *fakeClock
	notes  *notices
	w, ht  int
	client *api.Client
}

type notices struct {
	mu   sync.Mutex
	list []string
}

func (n *notices) add(title, body string) {
	n.mu.Lock()
	n.list = append(n.list, title+": "+body)
	n.mu.Unlock()
}

func (n *notices) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.list...)
}

func newRig(t *testing.T, o rigOpts) *rig {
	t.Helper()
	core := newFakeCore(t)
	client, err := api.New(core.srv.URL, "u", "")
	if err != nil {
		t.Fatal(err)
	}
	files := statefiles.NewMemory()
	clock := &fakeClock{}
	notes := &notices{}
	dir := t.TempDir()

	reg := app.NewRegistry()
	scope := home.Scope{ProjectID: "p1"}
	runner := &app.Runner{API: client, Notify: notes.add,
		Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in tests") }}
	ctrl := home.NewController(client, scope, nil)
	ctrl.Register(runner)
	composerui.NewController(client, clock).Register(runner)
	prof := theme.Profile{NoColor: true}
	home.Register(reg, home.New(ctrl, home.Options{Version: "9.9.9", Path: "/home/u/proj", Scope: scope, ProviderDialog: app.DialogProvider, NoColor: true}))
	session.Register(reg, session.Deps{Files: files, Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: client, Dir: dir})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: client})

	p := prefs.Default()
	if o.prefs != nil {
		o.prefs(&p)
	}
	opts := app.Options{Registry: reg, Runner: runner, Prefs: p, Prompt: o.prompt, Editor: o.editor, Getenv: o.getenv, Init: o.init}
	h := app.NewHeadless(opts, 100, 30)
	h.SendAll(api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Models: core.models},
		store.SessionsLoaded{Sessions: core.sessions},
		store.SessionCreated{Data: wire.SessionData{Session: core.sessions[0]}},
		store.SessionCreated{Data: wire.SessionData{Session: core.sessions[1]}},
		store.Navigate{Route: o.route},
	)
	return &rig{t: t, core: core, h: h, files: files, clock: clock, notes: notes, w: 100, ht: 30, client: client}
}

func (r *rig) screen() string {
	return strings.Join(termtest.New(r.h, r.w, r.ht).Grid().Rows(), "\n")
}

func (r *rig) typ(s string) {
	for _, c := range s {
		r.h.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
	}
}

func (r *rig) press(code rune, mod tea.KeyMod) { r.h.Send(tea.KeyPressMsg{Code: code, Mod: mod}) }
func (r *rig) enter()                          { r.press(tea.KeyEnter, 0) }
func (r *rig) esc()                            { r.press(tea.KeyEscape, 0) }
func (r *rig) up()                             { r.press(tea.KeyUp, 0) }
func (r *rig) down()                           { r.press(tea.KeyDown, 0) }
func (r *rig) tab()                            { r.press(tea.KeyTab, 0) }
func (r *rig) shiftTab()                       { r.press(tea.KeyTab, tea.ModShift) }

// agentNext, agentPrev, recentNext and recentPrev run the cycling actions with
// their default chords: shift+tab is agent next, agent previous has no chord
// (palette only), f2 and shift+f2 cycle the recent models.
func (r *rig) agentNext()     { r.shiftTab() }
func (r *rig) agentPrev()     { r.h.Send(app.RunAction{Action: keys.ActAgentPrev}) }
func (r *rig) recentNext()    { r.press(tea.KeyF2, 0) }
func (r *rig) recentPrev()    { r.press(tea.KeyF2, tea.ModShift) }
func (r *rig) paste(s string) { r.h.Send(tea.PasteMsg{Content: s}) }

func (r *rig) leader(c rune) {
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	r.h.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
}

func (r *rig) want(subs ...string) {
	r.t.Helper()
	s := r.screen()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			r.t.Fatalf("screen lacks %q:\n%s", sub, s)
		}
	}
}

func (r *rig) wantNot(subs ...string) {
	r.t.Helper()
	s := r.screen()
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			r.t.Fatalf("screen has %q:\n%s", sub, s)
		}
	}
}

func (r *rig) composerText() string { return r.h.Model().Input().Display() }

// prompts returns the decoded bodies of the prompts the Core received.
func (r *rig) prompts() []wire.PromptRequest {
	var out []wire.PromptRequest
	for _, c := range r.core.calls("POST", "/prompt") {
		var p wire.PromptRequest
		_ = json.Unmarshal([]byte(c.Body), &p)
		out = append(out, p)
	}
	return out
}

func session1() store.Route { return store.Route{Kind: store.RouteSession, SessionID: "s1"} }
