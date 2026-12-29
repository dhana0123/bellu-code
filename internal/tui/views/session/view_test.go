package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

type dialogsKey = dialogs.Key

// fakeAPI is a Core that records calls. It satisfies app.API and app.SessionAPI.
type fakeAPI struct {
	mu        sync.Mutex
	sessions  []wire.SessionInfo
	messages  map[string][]wire.MessageWithParts
	permReply []string
	permErr   error
	qReplies  [][][]string
	qDismiss  []string
	interrupt int
	calls     []string
	failOp    string
	exportErr error
	promptErr error
	prompts   []string
}

func (f *fakeAPI) rec(s string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
	if f.failOp == s {
		return errors.New("core said no")
	}
	return nil
}
func (f *fakeAPI) did(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == s {
			return true
		}
	}
	return false
}

func (f *fakeAPI) Messages(_ context.Context, id string) ([]wire.MessageWithParts, error) {
	return f.messages[id], nil
}
func (f *fakeAPI) Session(_ context.Context, id string) (wire.SessionInfo, error) {
	for _, in := range f.sessions {
		if in.ID == id {
			return in, nil
		}
	}
	return wire.SessionInfo{ID: id}, nil
}
func (f *fakeAPI) Permissions(context.Context) ([]wire.PermissionRequest, error) { return nil, nil }
func (f *fakeAPI) Questions(context.Context) ([]wire.QuestionRequest, error)     { return nil, nil }
func (f *fakeAPI) AllSessions(context.Context) ([]wire.SessionInfo, error)       { return f.sessions, nil }
func (f *fakeAPI) ReplyPermission(_ context.Context, _, _ string, r wire.PermissionReply) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.permReply = append(f.permReply, r.Reply)
	return f.permErr
}
func (f *fakeAPI) ReplyQuestion(_ context.Context, _, _ string, a [][]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.qReplies = append(f.qReplies, a)
	return nil
}
func (f *fakeAPI) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}
func (f *fakeAPI) CreateSession(context.Context, api.CreateSession) (wire.SessionInfo, error) {
	return wire.SessionInfo{ID: "new1", Title: "Fresh"}, f.rec("new")
}
func (f *fakeAPI) Rename(_ context.Context, id, title string) (wire.SessionInfo, error) {
	if err := f.rec("rename"); err != nil {
		return wire.SessionInfo{}, err
	}
	return wire.SessionInfo{ID: id, Title: title}, nil
}
func (f *fakeAPI) Delete(context.Context, string) error { return f.rec("delete") }
func (f *fakeAPI) Fork(_ context.Context, _, mid string) (wire.SessionInfo, error) {
	err := f.rec("fork:" + mid)
	return wire.SessionInfo{ID: "fork1", Title: "Forked"}, err
}
func (f *fakeAPI) Revert(_ context.Context, id, mid string, _ bool) (wire.SessionInfo, error) {
	err := f.rec("revert:" + mid)
	return wire.SessionInfo{ID: id, Title: "Work", Revert: &wire.Revert{MessageID: mid}}, err
}
func (f *fakeAPI) Unrevert(_ context.Context, id string) (wire.SessionInfo, error) {
	return wire.SessionInfo{ID: id, Title: "Work"}, f.rec("unrevert")
}
func (f *fakeAPI) Compact(context.Context, string) error { return f.rec("compact") }
func (f *fakeAPI) Interrupt(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interrupt++
	return nil
}
func (f *fakeAPI) Export(context.Context, string) (api.SessionExport, error) {
	return api.SessionExport{Version: 1, Session: wire.SessionInfo{ID: "s1"}}, f.exportErr
}
func (f *fakeAPI) Prompt(_ context.Context, _ string, in wire.PromptRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, in.Text)
	return f.promptErr
}
func (f *fakeAPI) Shell(context.Context, string, string) error           { return nil }
func (f *fakeAPI) Command(context.Context, string, string, string) error { return nil }
func (f *fakeAPI) Commands(context.Context, string) ([]api.CommandInfo, error) {
	return nil, nil
}
func (f *fakeAPI) DismissQuestion(_ context.Context, _, id, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.qDismiss = append(f.qDismiss, id)
	return nil
}

type rig struct {
	h     *app.Headless
	api   *fakeAPI
	v     *View
	files *statefiles.Store
	dir   string
	w, ht int
}

func textMsg(id, session, role string, seq int64, text string) wire.MessageWithParts {
	data, _ := json.Marshal(map[string]string{"text": text})
	return wire.MessageWithParts{
		Message: wire.Message{ID: id, SessionID: session, Seq: seq, Role: role, TimeCreated: 1700000000000 + seq},
		Parts:   []wire.Part{{ID: id + "-p", MessageID: id, SessionID: session, Type: "text", Data: data}},
	}
}

func newRig(t *testing.T, w, ht int, msgs ...wire.MessageWithParts) *rig {
	t.Helper()
	return newRigPrefs(t, w, ht, nil, msgs...)
}

// newRigPrefs is newRig with extension preferences set from the first frame.
func newRigPrefs(t *testing.T, w, ht int, ext map[string]any, msgs ...wire.MessageWithParts) *rig {
	t.Helper()
	f := &fakeAPI{messages: map[string][]wire.MessageWithParts{"s1": msgs}}
	f.sessions = []wire.SessionInfo{
		{ID: "s1", Title: "Work", ProjectID: "p1", Agent: "build", Directory: "/home/u/proj", TimeUpdated: 3,
			Model: &wire.ModelRef{ProviderID: "pr", ModelID: "m1"}, TokensInput: 500},
		{ID: "s2", Title: "Other", ProjectID: "p1", TimeUpdated: 2},
	}
	files := statefiles.NewMemory()
	dir := t.TempDir()
	reg := app.NewRegistry()
	v := Register(reg, Deps{Files: files, Profile: theme.Profile{NoColor: true}})
	// Sleep fails at once so toasts stay on screen instead of expiring.
	runner := &app.Runner{API: f, Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in tests") }}
	app.RegisterSessionEffects(runner, app.SessionEffects{API: f, Dir: dir})
	p := prefs.Default()
	// The rig draws no session header unless a test asks for it, so the
	// Timeline starts at the row under the tab strip.
	p.Ext = map[string]any{prefs.KeySessionHeader: false, prefs.KeyScrollbar: false}
	if ext != nil {
		for k, v := range ext {
			p.Ext[k] = v
		}
	}
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: p}, w, ht)
	h.SendAll(api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Models: []wire.ModelEntry{{ProviderID: "pr", ModelID: "m1", Name: "Model One", ContextLimit: 1000}}},
		store.SessionCreated{Data: wire.SessionData{Session: f.sessions[0]}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}},
	)
	return &rig{h: h, api: f, v: v, files: files, dir: dir, w: w, ht: ht}
}

func (r *rig) screen() string {
	return strings.Join(termtest.New(r.h, r.w, r.ht).Grid().Rows(), "\n")
}

func (r *rig) typ(s string) {
	for _, c := range s {
		r.h.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
	}
}
func (r *rig) enter() { r.h.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) }
func (r *rig) esc()   { r.h.Send(tea.KeyPressMsg{Code: tea.KeyEscape}) }
func (r *rig) down()  { r.h.Send(tea.KeyPressMsg{Code: tea.KeyDown}) }
func (r *rig) leader(c rune) {
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	r.h.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
}

// alt presses an alt chord that only the view handles: the keymap binds alt+up,
// alt+down and alt+a to tab and composer actions, so the key reaches the view
// directly, as it does after the key machine forwards a key it has no action for.
func (r *rig) alt(code rune) {
	c, err := keys.ParseChord(tea.Key{Code: code, Mod: tea.ModAlt}.Keystroke())
	if err != nil {
		panic(err)
	}
	out := r.v.Key(extEnv(r), dialogs.Key{Chord: c})
	for _, m := range out.Msgs {
		r.h.Send(m)
	}
	r.h.Send(tea.FocusMsg{}) // redraw
}

// run runs an action as if its shortcut was pressed.
func (r *rig) run(a keys.Action) { r.h.Send(app.RunAction{Action: a}) }

func (r *rig) want(t *testing.T, subs ...string) {
	t.Helper()
	s := r.screen()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Fatalf("screen lacks %q:\n%s", sub, s)
		}
	}
}
func (r *rig) wantNot(t *testing.T, subs ...string) {
	t.Helper()
	s := r.screen()
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			t.Fatalf("screen has %q:\n%s", sub, s)
		}
	}
}

func busy(r *rig) {
	in := r.api.sessions[0]
	in.Busy = true
	r.h.Send(store.SessionUpdated{Data: wire.SessionData{Session: in}})
}

func TestSessionHeaderAndStatusStrip(t *testing.T) {
	r := newRigPrefs(t, 100, 24, map[string]any{prefs.KeySessionHeader: true}, textMsg("m1", "s1", "user", 1, "hello"))
	// The title row shows the tokens, the context percent and the cost; the
	// prompt block shows agent and model.
	r.want(t, "Model One", "# Work", "500", "50%")
	r.wantNot(t, "Work · proj", "idle · connected", "pending")
	// A model without a known limit shows the placeholder instead of a number.
	st := r.h.State()
	st.Models = store.ModelCatalog{}
	if got := store.StatusStripOf(st, "s1").ContextText(); got != store.ContextPlaceholder {
		t.Fatalf("placeholder = %q", got)
	}
}
func TestSessionTimelineAndEmptyState(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello there"), textMsg("m2", "s1", "assistant", 2, "**bold** answer"))
	r.want(t, "hello there", "bold answer")
	e := newRig(t, 100, 24)
	e.want(t, "This session has no messages yet.")
}

func TestSessionLoadingIndicatorAfterOneSecond(t *testing.T) {
	reg := app.NewRegistry()
	v := Register(reg, Deps{Profile: theme.Profile{NoColor: true}})
	st := store.NewState()
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s9"}
	env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	if s := strings.Join(v.Render(env, 100, 20), "\n"); strings.Contains(s, LoadingText) {
		t.Fatalf("indicator shown before 1 s:\n%s", s)
	}
	v.Message(env, app.LoadingElapsed{SessionID: "s9"})
	if s := strings.Join(v.Render(env, 100, 20), "\n"); !strings.Contains(s, LoadingText) {
		t.Fatalf("indicator missing after 1 s:\n%s", s)
	}
	// The composer still takes input while loading.
	v.Key(env, keyText("a"))
	if env.Composer.Text() != "a" {
		t.Fatal("composer did not accept input while loading")
	}
	// The timer effect reports after the delay.
	runner := &app.Runner{Sleep: func(context.Context, time.Duration) error { return nil }}
	app.RegisterSessionEffects(runner, app.SessionEffects{API: &fakeAPI{}})
	out := runner.Run(context.Background(), store.NewEffect(app.EffSessionLoadTimer, "session_id", "s9"))
	if len(out) != 1 || out[0] != (app.LoadingElapsed{SessionID: "s9"}) {
		t.Fatalf("timer result = %v", out)
	}
}

func TestSessionPermissionPromptReplies(t *testing.T) {
	r := newRig(t, 100, 30, textMsg("m1", "s1", "user", 1, "go"))
	r.h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "perm1", SessionID: "s1", Tool: "shell", Target: "rm -rf build"}})
	r.want(t, "Permission required", "shell rm -rf build", "Allow once", "Allow always", "Deny")
	r.enter()
	if got := r.api.permReply; len(got) != 1 || got[0] != wire.ReplyAllowOnce {
		t.Fatalf("replies = %v", got)
	}
	// The Core accepted: the replied event removes the prompt.
	r.h.Send(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "perm1", SessionID: "s1", Reply: "allow-once"}})
	r.wantNot(t, "Permission required")
	// Failure keeps the prompt open and shows an error.
	r.api.permErr = errors.New("boom")
	r.h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "perm2", SessionID: "s1", Tool: "shell", Target: "ls"}})
	r.down()
	r.down()
	r.enter()
	if got := r.api.permReply[len(r.api.permReply)-1]; got != wire.ReplyReject {
		t.Fatalf("deny reply = %q", got)
	}
	r.want(t, "Permission required", "Could not send the permission reply")
}

func TestSessionPermissionPromptShowsEditDiff(t *testing.T) {
	data, _ := json.Marshal(map[string]any{"tool": "edit", "status": "running",
		"input": map[string]string{"filePath": "a.go", "oldString": "oldline", "newString": "newline"}})
	msg := textMsg("m1", "s1", "assistant", 1, "editing")
	msg.Parts = append(msg.Parts, wire.Part{ID: "t1", MessageID: "m1", SessionID: "s1", Type: "tool", CallID: "c1", Data: data})
	r := newRig(t, 100, 40, msg)
	r.h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "perm1", SessionID: "s1", Tool: "edit", Target: "a.go"}})
	s := r.screen()
	if i := strings.Index(s, "Permission required"); i < 0 || !strings.Contains(s[i:], "-oldline") || !strings.Contains(s[i:], "+newline") {
		t.Fatalf("diff missing from the prompt:\n%s", s)
	}
}

func question(multi bool) wire.QuestionRequest {
	return wire.QuestionRequest{ID: "q1", SessionID: "s1", Kind: "question", Items: []wire.QuestionItem{{
		Text: "Which one?", Multiple: multi, Options: []wire.Option{{Label: "Alpha"}, {Label: "Beta"}},
	}}}
}

func TestSessionQuestionPromptAnswers(t *testing.T) {
	r := newRig(t, 100, 30, textMsg("m1", "s1", "user", 1, "go"))
	r.h.Send(store.QuestionAsked{Data: question(false)})
	r.want(t, "Which one?", "Alpha", "Beta", "Type your own answer")
	r.down()
	r.enter()
	if len(r.api.qReplies) != 1 || r.api.qReplies[0][0][0] != "Beta" {
		t.Fatalf("answers = %v", r.api.qReplies)
	}
	// Empty answer: cursor on the free-text row with nothing typed is rejected.
	r.h.Send(store.QuestionReplied{Data: wire.QuestionRepliedData{ID: "q1", SessionID: "s1"}})
	r.h.Send(store.QuestionAsked{Data: question(false)})
	r.down()
	r.down()
	r.enter()
	if len(r.api.qReplies) != 1 {
		t.Fatalf("empty answer was sent: %v", r.api.qReplies)
	}
	r.want(t, AnswerRequired)
	r.typ("mine")
	r.enter()
	if len(r.api.qReplies) != 2 || r.api.qReplies[1][0][0] != "mine" {
		t.Fatalf("free text answers = %v", r.api.qReplies)
	}
	// Multiple choice collects every toggled option.
	r.h.Send(store.QuestionReplied{Data: wire.QuestionRepliedData{ID: "q1", SessionID: "s1"}})
	r.h.Send(store.QuestionAsked{Data: question(true)})
	r.h.Send(tea.KeyPressMsg{Code: ' ', Text: " "})
	r.down()
	r.h.Send(tea.KeyPressMsg{Code: ' ', Text: " "})
	r.enter()
	if got := r.api.qReplies[2][0]; len(got) != 2 || got[0] != "Alpha" || got[1] != "Beta" {
		t.Fatalf("multi answers = %v", got)
	}
	// Escape dismisses.
	r.h.Send(store.QuestionReplied{Data: wire.QuestionRepliedData{ID: "q1", SessionID: "s1"}})
	r.h.Send(store.QuestionAsked{Data: question(false)})
	r.esc()
	if len(r.api.qDismiss) != 1 {
		t.Fatalf("dismiss calls = %v", r.api.qDismiss)
	}
}

func TestSessionSidebarNarrowOverlayAndPersistedToggle(t *testing.T) {
	r := newRig(t, 80, 24, textMsg("m1", "s1", "user", 1, "go"))
	r.wantNot(t, "Changed files")
	r.leader('b')
	r.want(t, "Sessions", "Changed files", "Context", "Other")
	r.down()
	r.enter() // selects the second session and closes the overlay
	r.wantNot(t, "Changed files")
	if got := r.h.State().Route.SessionID; got != "s2" {
		t.Fatalf("route = %q, want s2", got)
	}
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	r.leader('b')
	r.esc()
	r.wantNot(t, "Changed files")
	// Wide terminal (more than 120 columns): the sidebar is docked by default and
	// hiding it persists in the data directory.
	dir := t.TempDir()
	files := statefiles.Open(dir, func(string) {})
	reg := app.NewRegistry()
	v := Register(reg, Deps{Files: files, Profile: theme.Profile{NoColor: true}})
	st := store.NewState()
	st.Size = store.Size{Width: 130, Height: 30}
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	if s := strings.Join(v.Render(env, 130, 30), "\n"); !strings.Contains(s, "Changed files") {
		t.Fatal("sidebar not docked at 130 columns")
	}
	if s := strings.Join(v.Render(env, 120, 30), "\n"); strings.Contains(s, "Changed files") {
		t.Fatal("sidebar docked at 120 columns")
	}
	v.Render(env, 130, 30)
	v.Action(env, keys.ActSidebar)
	if s := strings.Join(v.Render(env, 130, 30), "\n"); strings.Contains(s, "Changed files") {
		t.Fatal("sidebar still shown after hiding it")
	}
	if !statefiles.Open(dir, func(string) {}).SidebarHidden() {
		t.Fatal("hiding not persisted")
	}
	// A subagent session never has the sidebar, docked or not.
	st.Sessions = map[string]*store.SessionState{"s1": {Meta: wire.SessionInfo{ID: "s1", ParentID: "p"}}}
	env = app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	v2 := New(Deps{Profile: theme.Profile{NoColor: true}})
	if s := strings.Join(v2.Render(env, 130, 30), "\n"); strings.Contains(s, "Changed files") {
		t.Fatal("sidebar shown in a subagent session")
	}
}
func TestSessionPendingBadgesAndSidebarSections(t *testing.T) {
	data, _ := json.Marshal(map[string]any{"tool": "todo", "status": "completed",
		"input": map[string]any{"todos": []map[string]string{{"content": "write tests", "status": "pending"}}}})
	msg := textMsg("m1", "s1", "assistant", 1, "ok")
	msg.Parts = append(msg.Parts, wire.Part{ID: "t1", MessageID: "m1", SessionID: "s1", Type: "tool", Data: data})
	r := newRig(t, 80, 40, msg)
	r.h.SendAll(
		store.SessionDiff{Data: wire.SessionDiffData{SessionID: "s1", Files: []wire.FileChange{{Path: "main.go", Additions: 3, Deletions: 1}}}},
		store.PermissionRequested{Data: wire.PermissionRequest{ID: "pp", SessionID: "s2", Tool: "shell", Target: "ls"}},
	)
	r.leader('b')
	// A pending request is no badge: it shows as the dock above the Composer (8.11).
	r.want(t, "Other", "main.go", "+3 -1", "Todos", "write tests", "Usage", "Cost $")
	r.wantNot(t, "●", "pending")
	r.esc()
}

func TestSessionInterruptDoublePress(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "go"))
	r.esc() // idle: no action
	if r.api.interrupt != 0 {
		t.Fatal("interrupt called on an idle session")
	}
	busy(r)
	r.esc()
	if r.api.interrupt != 1 {
		t.Fatalf("first press interrupts: %d", r.api.interrupt)
	}
	r.want(t, "esc again to interrupt")
	r.wantNot(t, "Interrupting")
	r.esc()
	if r.api.interrupt != 2 {
		t.Fatalf("second press within 2 s confirms: %d", r.api.interrupt)
	}
	r.wantNot(t, "again to confirm", "Interrupting")
}

func TestSessionUndoRedoAndRestore(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "first prompt"), textMsg("m2", "s1", "assistant", 2, "answer"),
		textMsg("m3", "s1", "user", 3, "second prompt"), textMsg("m4", "s1", "assistant", 4, "answer two"))
	r.leader('r') // redo with nothing reverted
	r.want(t, NothingToRedo)
	r.leader('u')
	if !r.api.did("revert:m3") {
		t.Fatalf("undo target wrong: %v", r.api.calls)
	}
	if got := r.h.Model().Composer().Text(); got != "second prompt" {
		t.Fatalf("composer = %q", got)
	}
	// A failed revert leaves the composer text alone.
	r2 := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "only"))
	r2.api.failOp = "revert:m1"
	r2.typ("draft")
	r2.leader('u')
	if got := r2.h.Model().Composer().Text(); got != "draft" {
		t.Fatalf("composer after failure = %q", got)
	}
	r2.want(t, "Could not revert the session")
	// Redo with a reverted session calls the Core.
	st := r.h.State()
	if st.Sessions["s1"].Reverted == nil {
		t.Fatal("reverted state not applied")
	}
	r.leader('r')
	if !r.api.did("unrevert") {
		t.Fatal("redo did not call unrevert")
	}
}

func TestSessionNewRenameDeleteFork(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.openAction(t, "New")
	if got := r.h.State().Route.SessionID; got != "new1" {
		t.Fatalf("new session not opened: %q", got)
	}
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	// Rename through the session actions dialog; an empty title keeps the dialog open.
	r.openRename(t)
	for i := 0; i < 10; i++ {
		r.h.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	r.enter()
	r.want(t, "The title is empty")
	r.typ("Renamed")
	r.enter()
	if !r.api.did("rename") || r.h.State().Sessions["s1"].Meta.Title != "Renamed" {
		t.Fatalf("rename not applied: %v %q", r.api.calls, r.h.State().Sessions["s1"].Meta.Title)
	}
	// Delete asks first and names the title.
	r.openAction(t, "Delete")
	r.want(t, "Delete \"Renamed\"")
	r.typ("n")
	if r.api.did("delete") {
		t.Fatal("deleted after cancel")
	}
	r.openAction(t, "Delete")
	r.typ("y")
	if !r.api.did("delete") || r.h.State().Route.Kind != store.RouteHome {
		t.Fatalf("delete: calls=%v route=%v", r.api.calls, r.h.State().Route)
	}
}

// openAction opens the session actions dialog and picks the entry containing name.
func (r *rig) openAction(t *testing.T, name string) {
	t.Helper()
	r.alt('a')
	r.typ(strings.ToLower(name))
	r.enter()
}
func (r *rig) openRename(t *testing.T) { t.Helper(); r.openAction(t, "Rename") }

func TestSessionRenameCoreFailureKeepsInput(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.api.failOp = "rename"
	r.openAction(t, "Rename")
	r.typ(" X")
	r.enter()
	r.want(t, "Rename session", "Work X")
	if r.h.State().Sessions["s1"].Meta.Title != "Work" {
		t.Fatal("title changed despite the failure")
	}
}

func TestSessionForkFromMessageAndMessageActions(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"), textMsg("m2", "s1", "assistant", 2, "world"))
	r.alt(tea.KeyUp) // selects the last message
	r.want(t, "assistant: world")
	r.alt(tea.KeyUp)
	r.want(t, "user: hello")
	r.alt(tea.KeyEnter)
	r.want(t, "Message actions", "Copy message", "Revert to this message", "Fork from this message", "View raw content")
	r.typ("fork")
	r.enter()
	if !r.api.did("fork:m1") {
		t.Fatalf("fork ran on the wrong message: %v", r.api.calls)
	}
	if got := r.h.State().Route.SessionID; got != "fork1" {
		t.Fatalf("forked session not opened: %q", got)
	}
	// The original session stays untouched.
	if r.h.State().Sessions["s1"].Meta.Title != "Work" {
		t.Fatal("original changed")
	}
}

func TestSessionMessageActionRawAndCopy(t *testing.T) {
	var copied string
	old := Copy
	Copy = func(s string) error { copied = s; return nil }
	defer func() { Copy = old }()
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.alt(tea.KeyUp)
	r.alt(tea.KeyEnter)
	r.typ("copy")
	r.enter()
	if copied != "hello" {
		t.Fatalf("copied %q", copied)
	}
	r.alt(tea.KeyEnter)
	r.typ("raw")
	r.enter()
	r.want(t, "Raw content", "[text]")
}

func TestSessionCompactProgressAndResultRows(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.leader('c')
	r.want(t, "Session compacted")
	if !r.api.did("compact") {
		t.Fatal("compact not called")
	}
	// The progress row shows while the request runs.
	env := app.Env{State: r.h.State(), Composer: composer.NewBuffer(), Now: time.Now()}
	v := New(Deps{Profile: theme.Profile{NoColor: true}})
	v.Action(env, keys.ActCompact)
	if s := strings.Join(v.Render(env, 100, 20), "\n"); !strings.Contains(s, "Compacting session") {
		t.Fatalf("no progress row:\n%s", s)
	}
	// Failure becomes an error row and keeps the messages.
	r2 := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r2.api.failOp = "compact"
	r2.leader('c')
	r2.want(t, "Compaction failed", "hello")
}

func TestSessionExportWritesFileAndNoPartialOnFailure(t *testing.T) {
	// The export action opens the Export_Options dialog (Requirement 21.73).
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.leader('x')
	r.want(t, "Export session", "Include thinking", "Include timestamps")
	r.esc()
	// The plain JSON export effect it replaced still writes a new file each time
	// and leaves no partial file when the Core fails.
	run := func(f *fakeAPI, dir string) []any {
		runner := &app.Runner{}
		app.RegisterSessionEffects(runner, app.SessionEffects{API: f, Dir: dir})
		return runner.Run(context.Background(), store.NewEffect(app.EffSessionExport, "session_id", "s1"))
	}
	f := &fakeAPI{messages: map[string][]wire.MessageWithParts{"s1": {textMsg("m1", "s1", "user", 1, "hello")}}}
	f.sessions = []wire.SessionInfo{{ID: "s1", Title: "Work"}}
	dir := t.TempDir()
	run(f, dir)
	files, _ := filepath.Glob(filepath.Join(dir, "bellu-session-s1*.json"))
	if len(files) != 1 {
		t.Fatalf("export files = %v", files)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, ".bellu-export-*")); len(tmp) != 0 {
		t.Fatalf("temp file left: %v", tmp)
	}
	run(f, dir) // a second export never overwrites the first
	if files, _ = filepath.Glob(filepath.Join(dir, "bellu-session-s1*.json")); len(files) != 2 {
		t.Fatalf("second export overwrote: %v", files)
	}
	f2 := &fakeAPI{exportErr: errors.New("export failed")}
	dir2 := t.TempDir()
	run(f2, dir2)
	if entries, _ := os.ReadDir(dir2); len(entries) != 0 {
		t.Fatalf("partial file created: %v", entries)
	}
}
func TestSessionToastsAndUpdateBanner(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: "s1", Error: json.RawMessage(`{"message":"provider exploded"}`)}, At: 1})
	r.want(t, "provider exploded")
	// An error toast stays until dismissed.
	r.alt('t')
	r.wantNot(t, "x provider exploded")
	// The update banner row is gone from the session (Requirement 8.2).
	st := r.h.State()
	st.Update = &store.UpdateBanner{Version: "9.9.9"}
	env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
	v := New(Deps{Profile: theme.Profile{NoColor: true}})
	if s := strings.Join(v.Render(env, 100, 20), "\n"); strings.Contains(s, "Update available") {
		t.Fatalf("banner shown:\n%s", s)
	}
}
func TestSessionSubmitKeepsTextOnFailure(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	r.api.promptErr = errors.New("rejected")
	r.typ("do it")
	r.enter()
	if got := r.h.Model().Composer().Text(); got != "do it" {
		t.Fatalf("text lost on failure: %q", got)
	}
	r.api.promptErr = nil
	r.enter()
	if got := r.h.Model().Composer().Text(); got != "" {
		t.Fatalf("text kept after success: %q", got)
	}
	if len(r.api.prompts) != 2 {
		t.Fatalf("prompts = %v", r.api.prompts)
	}
}

func TestSessionScrollAndNewContentIndicator(t *testing.T) {
	var msgs []wire.MessageWithParts
	for i := 1; i <= 60; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		msgs = append(msgs, textMsg("m"+itoa(i), "s1", role, int64(i), "line "+itoa(i)))
	}
	r := newRig(t, 100, 20, msgs...)
	r.want(t, "line 60")
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyHome})
	r.want(t, "line 1")
	r.wantNot(t, "line 60")
	r.h.Send(store.MessageUpdated{Data: wire.MessageUpdatedData{Message: wire.Message{ID: "m61", SessionID: "s1", Seq: 61, Role: "assistant"}}})
	r.h.Send(store.PartUpdated{Data: wire.PartUpdatedData{Part: wire.Part{ID: "p61", MessageID: "m61", SessionID: "s1", Type: "text", Data: json.RawMessage(`{"text":"late"}`)}}})
	r.want(t, "New content below")
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyEnd})
	r.wantNot(t, "New content below")
}

func keyText(s string) (k dialogsKey) { return dialogsKey{Text: s} }
func keyChord(s string) dialogsKey {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	return dialogsKey{Chord: c}
}

func TestSessionRootHooks(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hello"))
	// The new-session shortcut creates a session through the Core and opens it.
	r.leader('n')
	if got := r.h.State().Route.SessionID; got != "new1" {
		t.Fatalf("new-session shortcut: route %q", got)
	}
}
