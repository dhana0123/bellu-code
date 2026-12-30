package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/gorilla/websocket"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// fakeCore is a Core with canned panel data. It also satisfies app.API.
type fakeCore struct {
	mu       sync.Mutex
	diffErr  error
	files    []wire.FileChange
	calls    []string
	treeErr  error
	inbox    []api.InboxItem
	projects []string
}

func (f *fakeCore) rec(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeCore) Messages(context.Context, string) ([]wire.MessageWithParts, error) {
	return nil, nil
}
func (f *fakeCore) Permissions(context.Context) ([]wire.PermissionRequest, error) { return nil, nil }
func (f *fakeCore) Questions(context.Context) ([]wire.QuestionRequest, error)     { return nil, nil }
func (f *fakeCore) AllSessions(context.Context) ([]wire.SessionInfo, error) {
	return []wire.SessionInfo{{ID: "s1", Title: "Work", ProjectID: "proj1"}}, nil
}
func (f *fakeCore) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fakeCore) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (f *fakeCore) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}
func (f *fakeCore) Session(_ context.Context, id string) (wire.SessionInfo, error) {
	return wire.SessionInfo{ID: id, Title: "Work", ProjectID: "proj1"}, nil
}

func (f *fakeCore) Diff(_ context.Context, id string, patches bool) ([]wire.FileChange, error) {
	f.rec("diff")
	if !patches {
		return nil, errors.New("patches expected")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files, f.diffErr
}
func (f *fakeCore) Tree(_ context.Context, _ string, p string) (api.TreeListing, error) {
	f.rec("tree:" + p)
	if f.treeErr != nil {
		return api.TreeListing{}, f.treeErr
	}
	return api.TreeListing{Path: p, Entries: []api.TreeEntry{{Name: "main.go", Path: "main.go"}}}, nil
}
func (f *fakeCore) File(_ context.Context, _ string, p string) (api.FileContent, error) {
	f.rec("file:" + p)
	return api.FileContent{Content: "package main\n"}, nil
}
func (f *fakeCore) Context(context.Context, string) (api.ContextUsage, error) {
	return api.ContextUsage{Model: "a/b", Limit: 1000, Used: 500, Parts: []api.ContextPart{{Kind: "system", Tokens: 500}}}, nil
}
func (f *fakeCore) Stats(context.Context, string) (api.SessionStats, error) {
	return api.SessionStats{}, errors.New("stats are down")
}
func (f *fakeCore) Background(context.Context, string) ([]api.BackgroundChild, error) {
	return []api.BackgroundChild{{Agent: "explore", SessionID: "c1"}}, nil
}
func (f *fakeCore) Shells(context.Context) ([]api.ShellInfo, error) { return nil, nil }
func (f *fakeCore) Inbox(context.Context, string) ([]api.InboxItem, error) {
	return f.inbox, nil
}
func (f *fakeCore) Worktrees(_ context.Context, project string) ([]api.Worktree, error) {
	f.mu.Lock()
	f.projects = append(f.projects, project)
	f.mu.Unlock()
	return []api.Worktree{{Branch: "feat", Directory: "/w/feat"}}, nil
}
func (f *fakeCore) Schedules(context.Context, string) ([]api.Schedule, error) {
	return []api.Schedule{{ID: "sc1", Name: "nightly", Status: "active", When: api.ScheduleWhen{Every: "1d"}}}, nil
}
func (f *fakeCore) Artifacts(context.Context, string) ([]api.Artifact, error) {
	return []api.Artifact{{ID: "a1", Title: "Report", Entry: "index.md", Version: 1}}, nil
}
func (f *fakeCore) ArtifactPreview(context.Context, string) (api.ArtifactPreview, error) {
	return api.ArtifactPreview{Content: "# Report\n"}, nil
}

func newHarness(t *testing.T, f *fakeCore, dial app.TerminalDialer) *app.Headless {
	t.Helper()
	reg := app.NewRegistry()
	session.Register(reg, session.Deps{Profile: theme.Profile{NoColor: true}})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterPanels(reg, app.Panels{Profile: theme.Profile{NoColor: true}})
	runner := &app.Runner{API: f}
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: f, Dial: dial})
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: panelPrefs()}, 100, 30)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	return h
}

// panelPrefs are the default preferences with user bindings for the terminal
// panel actions that act inside the shown panel. Their default Chord_List is
// empty (palette only); a user binding in the dialog context still applies.
func panelPrefs() prefs.Prefs {
	p := prefs.Default()
	p.Keybindings = map[string][]string{
		string(keys.ActTerminalFullscreen): {"alt+="},
		string(keys.ActTerminalTabs):       {"alt+-"},
	}
	return p
}

func press(h *app.Headless, chords ...string) {
	for _, s := range chords {
		switch s {
		case "esc":
			h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
		case "enter":
			h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "down":
			h.Send(tea.KeyPressMsg{Code: tea.KeyDown})
		case "left":
			h.Send(tea.KeyPressMsg{Code: tea.KeyLeft})
		case "ctrl+p":
			h.Send(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
		case "ctrl+]":
			h.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
		case "ctrl+x":
			h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
		default:
			for _, r := range s {
				h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
		}
	}
}

func frame(h *app.Headless) string {
	return strings.Join(termtest.New(h, 100, 30).Grid().Rows(), "\n")
}

func topKind(h *app.Headless) store.DialogKind {
	if d, ok := h.State().TopDialog(); ok {
		return d.Kind
	}
	return ""
}

func openFromPalette(h *app.Headless, a keys.Action) {
	press(h, "ctrl+p")
	press(h, keys.Title(a))
	press(h, "enter")
}

func TestEveryPanelIsReachableFromThePalette(t *testing.T) {
	h := newHarness(t, &fakeCore{}, nil)
	want := map[keys.Action]store.DialogKind{
		keys.ActPanelChanges: panels.KindChanges, keys.ActPanelFiles: panels.KindFiles,
		keys.ActPanelContext: panels.KindContext, keys.ActPanelTasks: panels.KindTasks,
		keys.ActPanelQueue: panels.KindQueue, keys.ActPanelWorktrees: panels.KindWorktrees,
		keys.ActPanelSchedules: panels.KindSchedules, keys.ActPanelArtifacts: panels.KindArtifacts,
		keys.ActPanelTerminal: panels.KindTerminal,
	}
	for a, kind := range want {
		openFromPalette(h, a)
		if got := topKind(h); got != kind {
			t.Fatalf("%s opened %q, want %q\n%s", a, got, kind, frame(h))
		}
		press(h, "esc")
		if topKind(h) != "" {
			t.Fatalf("%s: esc did not close the panel", kind)
		}
	}
}

func TestPanelsOpenFromShortcuts(t *testing.T) {
	h := newHarness(t, &fakeCore{files: []wire.FileChange{{Path: "a.go", Additions: 2, Deletions: 1}}}, nil)
	// The Changes panel has no default chord (palette only); the terminal
	// panel toggles with <leader>t.
	openFromPalette(h, keys.ActPanelChanges)
	if topKind(h) != panels.KindChanges || !strings.Contains(frame(h), "a.go  +2 -1") {
		t.Fatalf("palette changes:\n%s", frame(h))
	}
	press(h, "esc")
	press(h, "ctrl+x", "t")
	if topKind(h) != panels.KindTerminal {
		t.Fatalf("leader t:\n%s", frame(h))
	}
}

func TestPanelsShowCoreData(t *testing.T) {
	f := &fakeCore{inbox: []api.InboxItem{{Seq: 2, Kind: "prompt", Status: "pending", Text: "second"}, {Seq: 1, Kind: "prompt", Status: "pending", Text: "first"}}}
	h := newHarness(t, f, nil)
	for a, want := range map[keys.Action]string{
		keys.ActPanelFiles:     "main.go",
		keys.ActPanelContext:   "500 of 1000 tokens (50%)",
		keys.ActPanelTasks:     "explore  session c1",
		keys.ActPanelQueue:     " 1. first",
		keys.ActPanelWorktrees: "feat  /w/feat",
		keys.ActPanelSchedules: "nightly  every 1d  active",
		keys.ActPanelArtifacts: "Report  v1  index.md",
	} {
		openFromPalette(h, a)
		if s := frame(h); !strings.Contains(s, want) {
			t.Errorf("%s: missing %q in\n%s", a, want, s)
		}
		press(h, "esc")
	}
	if f.projects[0] != "proj1" {
		t.Fatalf("worktrees asked for project %v", f.projects)
	}
	openFromPalette(h, keys.ActPanelContext)
	if s := frame(h); !strings.Contains(s, "could not load the statistics: stats are down") {
		t.Fatalf("partial failure not shown:\n%s", s)
	}
}

func TestPanelOutsideASessionSaysSo(t *testing.T) {
	h := newHarness(t, &fakeCore{}, nil)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	openFromPalette(h, keys.ActPanelChanges)
	if s := frame(h); !strings.Contains(s, app.NoSessionForPanel[:20]) {
		t.Fatalf("no notice:\n%s", s)
	}
}

func TestFailedRequestNamesThePanelAndRetries(t *testing.T) {
	f := &fakeCore{diffErr: errors.New("core is down")}
	h := newHarness(t, f, nil)
	openFromPalette(h, keys.ActPanelChanges)
	s := frame(h)
	if !strings.Contains(s, "Changes panel: could not load the changed files: core is down") || !strings.Contains(s, "r to retry") {
		t.Fatalf("error not shown:\n%s", s)
	}
	f.mu.Lock()
	f.diffErr, f.files = nil, []wire.FileChange{{Path: "ok.go", Additions: 1}}
	f.mu.Unlock()
	press(h, "r")
	if s := frame(h); strings.Contains(s, "could not load") || !strings.Contains(s, "ok.go  +1 -0") {
		t.Fatalf("retry did not load:\n%s", s)
	}
	// The data stays when a later reload fails, and the rest of the UI works.
	f.mu.Lock()
	f.diffErr = errors.New("again")
	f.mu.Unlock()
	press(h, "r")
	if s := frame(h); !strings.Contains(s, "again") || !strings.Contains(s, "ok.go") {
		t.Fatalf("data lost on failed reload:\n%s", s)
	}
	press(h, "esc")
	press(h, "hello")
	if got := h.Model().Composer().Text(); got != "hello" {
		t.Fatalf("composer not usable: %q", got)
	}
}

func TestEscapeKeepsComposerAndTimelineUnchanged(t *testing.T) {
	h := newHarness(t, &fakeCore{}, nil)
	press(h, "draft text")
	before := frame(h)
	cursorBefore := h.Model().Composer().Text()
	openFromPalette(h, keys.ActPanelChanges)
	press(h, "down", "esc")
	if topKind(h) != "" {
		t.Fatal("panel still open")
	}
	if got := h.Model().Composer().Text(); got != cursorBefore || got != "draft text" {
		t.Fatalf("composer text %q", got)
	}
	if after := frame(h); after != before {
		t.Fatalf("frame changed after the panel closed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s1" {
		t.Fatalf("route changed: %+v", r)
	}
}

// ---- terminal ----

// termServer is a fake terminal endpoint: it greets, records the input and
// resize frames, and echoes input.
type termServer struct {
	mu      sync.Mutex
	input   strings.Builder
	resizes []map[string]any
	closed  chan struct{}
	failAt  int // first attach fails with 409 while > 0
	dropAt  bool
	attach  int
}

func (s *termServer) handler() http.Handler {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.attach++
		fail := s.failAt > 0
		if fail {
			s.failAt--
		}
		drop := s.dropAt
		s.mu.Unlock()
		if fail {
			http.Error(w, "session folder is not available", http.StatusConflict)
			return
		}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() {
			c.Close()
			select {
			case s.closed <- struct{}{}:
			default:
			}
		}()
		_ = c.WriteMessage(websocket.BinaryMessage, []byte("$ "))
		if drop {
			return // closes without a close frame
		}
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			s.mu.Lock()
			if kind == websocket.TextMessage {
				var m map[string]any
				_ = json.Unmarshal(data, &m)
				s.resizes = append(s.resizes, m)
			} else {
				s.input.Write(data)
			}
			s.mu.Unlock()
			if kind == websocket.BinaryMessage {
				_ = c.WriteMessage(websocket.BinaryMessage, data)
			}
		}
	})
}

func (s *termServer) got() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.input.String()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// idleConn makes a read that finds nothing for a moment report a timeout, the
// way a connection with a read deadline does. The headless driver runs effects
// inline, so a read must not block for ever.
type idleConn struct {
	c    *websocket.Conn
	in   chan readResult
	wait time.Duration
}
type readResult struct {
	kind int
	data []byte
	err  error
}
type timeoutErr struct{}

func (timeoutErr) Error() string   { return "idle" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

var _ net.Error = timeoutErr{}

func newIdleConn(c *websocket.Conn, wait time.Duration) *idleConn {
	ic := &idleConn{c: c, in: make(chan readResult, 16), wait: wait}
	go func() {
		for {
			k, d, err := c.ReadMessage()
			ic.in <- readResult{k, d, err}
			if err != nil {
				return
			}
		}
	}()
	return ic
}
func (i *idleConn) ReadMessage() (int, []byte, error) {
	select {
	case r := <-i.in:
		if r.err != nil {
			i.in <- r // later reads see the same error
		}
		return r.kind, r.data, r.err
	case <-time.After(i.wait):
		return 0, nil, timeoutErr{}
	}
}
func (i *idleConn) WriteMessage(k int, d []byte) error { return i.c.WriteMessage(k, d) }
func (i *idleConn) Close() error                       { return i.c.Close() }

func terminalHarness(t *testing.T, s *termServer) (*app.Headless, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	client, err := api.New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, sid string, cols, rows int) (app.TermConn, error) {
		c, err := client.Terminal(ctx, sid, cols, rows)
		if err != nil {
			return nil, err
		}
		return newIdleConn(c, 150*time.Millisecond), nil
	}
	return newHarness(t, &fakeCore{}, dial), srv
}

func TestTerminalForwardsKeysAndSizeAndDetaches(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4)}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	if topKind(h) != panels.KindTerminal || !strings.Contains(frame(h), "▌ $") || !strings.Contains(frame(h), "attached") {
		t.Fatalf("terminal not attached:\n%s", frame(h))
	}
	press(h, "ls", "enter")
	eventually(t, "input at the shell", func() bool { return s.got() == "ls\r" })
	press(h, "esc") // goes to the shell, not to the panel
	if topKind(h) != panels.KindTerminal {
		t.Fatal("esc closed the terminal panel")
	}
	eventually(t, "esc at the shell", func() bool { return s.got() == "ls\r\x1b" })

	h.Send(tea.WindowSizeMsg{Width: 70, Height: 18})
	eventually(t, "the resize frame", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.resizes) == 1
	})
	s.mu.Lock()
	r := s.resizes[0]
	s.mu.Unlock()
	if r["type"] != "resize" || r["cols"] != float64(62) || r["rows"] != float64(11) {
		t.Fatalf("resize frame %v", r)
	}

	press(h, "ctrl+]")
	if topKind(h) != "" {
		t.Fatalf("panel-close did not detach:\n%s", frame(h))
	}
	select {
	case <-s.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("the terminal connection stayed open after detach")
	}
	if r := h.State().Route; r.Kind != store.RouteSession {
		t.Fatalf("route %+v", r)
	}
	press(h, "back")
	if got := h.Model().Composer().Text(); got != "back" {
		t.Fatalf("Session_View not usable after detach: %q", got)
	}
}

func TestTerminalAttachFailureKeepsSessionUsable(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4), failAt: 1}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	if f := frame(h); !strings.Contains(f, "Could not attach the terminal: session folder is not available") {
		t.Fatalf("attach error not shown:\n%s", f)
	}
	press(h, "r") // attach again: the endpoint works now
	if f := frame(h); !strings.Contains(f, "attached") || !strings.Contains(f, "▌ $") {
		t.Fatalf("re-attach failed:\n%s", f)
	}
	press(h, "ctrl+]")
	press(h, "ok")
	if got := h.Model().Composer().Text(); got != "ok" {
		t.Fatalf("composer %q", got)
	}
}

func TestTerminalDropShowsErrorAndEscCloses(t *testing.T) {
	s := &termServer{closed: make(chan struct{}, 4), dropAt: true}
	h, _ := terminalHarness(t, s)
	openFromPalette(h, keys.ActPanelTerminal)
	eventually(t, "the drop", func() bool { return strings.Contains(frame(h), "The terminal connection dropped") })
	press(h, "esc")
	if topKind(h) != "" {
		t.Fatal("esc did not close the dropped terminal panel")
	}
	press(h, "fine")
	if got := h.Model().Composer().Text(); got != "fine" {
		t.Fatalf("composer %q", got)
	}
}

func TestTerminalWithoutDialerReportsIt(t *testing.T) {
	h := newHarness(t, &fakeCore{}, nil)
	openFromPalette(h, keys.ActPanelTerminal)
	if f := frame(h); !strings.Contains(f, "Could not attach the terminal") {
		t.Fatalf("no error:\n%s", f)
	}
}
