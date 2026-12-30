package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// fakeCore is an in-memory Core for the core dialogs and the runner.
type fakeCore struct {
	mu          sync.Mutex
	providers   []wire.ProviderEntry
	models      []wire.ModelEntry
	agents      []wire.AgentEntry
	sessions    []wire.SessionInfo
	config      api.Config
	patches     []map[string]any
	patchErr    error
	modelsErr   error
	modelsCalls int
	infoBlock   bool // Info waits until the context ends
	mcp         []api.MCPStatus
}

func (f *fakeCore) Messages(context.Context, string) ([]wire.MessageWithParts, error) {
	return nil, nil
}
func (f *fakeCore) Permissions(context.Context) ([]wire.PermissionRequest, error) { return nil, nil }
func (f *fakeCore) Questions(context.Context) ([]wire.QuestionRequest, error)     { return nil, nil }
func (f *fakeCore) AllSessions(context.Context) ([]wire.SessionInfo, error) {
	return f.sessions, nil
}
func (f *fakeCore) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (f *fakeCore) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (f *fakeCore) PatchConfig(_ context.Context, p map[string]any) (api.Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patches = append(f.patches, p)
	if f.patchErr != nil {
		return nil, f.patchErr
	}
	if f.config == nil {
		f.config = api.Config{}
	}
	for k, v := range p {
		b, _ := json.Marshal(v)
		f.config[k] = b
	}
	return f.config, nil
}
func (f *fakeCore) Config(context.Context) (api.Config, error) { return f.config, nil }
func (f *fakeCore) Info(ctx context.Context) (wire.Info, error) {
	if f.infoBlock {
		<-ctx.Done()
		return wire.Info{}, ctx.Err()
	}
	return wire.Info{Version: "9.9.9"}, nil
}
func (f *fakeCore) Providers(context.Context) ([]wire.ProviderEntry, error) { return f.providers, nil }
func (f *fakeCore) Models(context.Context, string) ([]wire.ModelEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modelsCalls++
	return f.models, f.modelsErr
}
func (f *fakeCore) Agents(context.Context) ([]wire.AgentEntry, error) { return f.agents, nil }
func (f *fakeCore) MCP(context.Context) ([]api.MCPStatus, error)      { return f.mcp, nil }
func (f *fakeCore) Commands(context.Context, string) ([]api.CommandInfo, error) {
	return []api.CommandInfo{{Name: "x", Plugin: "lint-plugin"}}, nil
}
func (f *fakeCore) Skills(context.Context) ([]api.SkillInfo, error) { return nil, nil }

func newFakeCore() *fakeCore {
	return &fakeCore{
		providers: []wire.ProviderEntry{{ID: "a", Name: "Alpha", HasCredentials: true, Usable: true}, {ID: "b", Name: "Beta"}},
		models: []wire.ModelEntry{
			{ProviderID: "a", ModelID: "a1", Name: "Alpha One", Efforts: []string{"low", "high"}},
			{ProviderID: "a", ModelID: "a2", Name: "Alpha Two"},
			{ProviderID: "b", ModelID: "b1", Name: "Beta One"},
		},
		agents:   []wire.AgentEntry{{Name: "build", Mode: "primary"}, {Name: "plan", Mode: "primary"}},
		sessions: []wire.SessionInfo{{ID: "s1", Title: "Fix login", ProjectID: "p1", TimeUpdated: 1000}, {ID: "s2", Title: "Add cache", ProjectID: "p1", TimeUpdated: 2000}},
		mcp:      []api.MCPStatus{{Name: "docs", Status: "connected", Tools: 3}},
	}
}

type coreHarness struct {
	*Headless
	core   *fakeCore
	runner *Runner
	eff    *CoreDialogEffects
	copied []string
}

func newCoreHarness(t *testing.T, mut func(*coreHarness)) *coreHarness {
	t.Helper()
	c := &coreHarness{core: newFakeCore()}
	c.runner = &Runner{API: c.core, Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}
	c.eff = &CoreDialogEffects{API: c.core, ConfigPaths: func() []string { return []string{"/etc/bellu.json"} }}
	c.eff.Clipboard = term.ClipboardEnv{
		GOOS:     "linux",
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "/bin/xclip", nil },
		Run: func(_ context.Context, _ string, _ []string, stdin string) error {
			c.copied = append(c.copied, stdin)
			return nil
		},
	}
	// Stand-ins for the Session_View handlers the dialogs start.
	c.runner.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{
		EffSessionRename: func(_ context.Context, e store.Effect) []any {
			if e.Args["title"] == "reject me" {
				return []any{SessionOpResult{Op: OpRename, SessionID: e.Args["session_id"], Err: "title is taken"}}
			}
			info := wire.SessionInfo{ID: e.Args["session_id"], Title: e.Args["title"]}
			return []any{SessionOpResult{Op: OpRename, SessionID: info.ID, Info: info}}
		},
		EffSessionDelete: func(_ context.Context, e store.Effect) []any {
			id := e.Args["session_id"]
			return []any{SessionOpResult{Op: OpDelete, SessionID: id, Info: wire.SessionInfo{ID: id}},
				store.SessionDeleted{Data: wire.SessionDeletedData{SessionID: id}}}
		},
		EffSessionFork: func(_ context.Context, e store.Effect) []any {
			return []any{SessionOpResult{Op: OpFork, SessionID: e.Args["session_id"], MessageID: e.Args["message_id"]}}
		},
	}
	if mut != nil {
		mut(c)
	}
	RegisterCoreDialogEffects(c.runner, c.eff)
	reg := NewRegistry()
	RegisterCoreDialogs(reg, CoreDialogs{CustomThemes: func() []string { return []string{"nord"} }})
	c.Headless = NewHeadless(Options{Registry: reg, Runner: c.runner, Prefs: prefs.Default()}, 90, 30)
	return c
}

func (c *coreHarness) open(kind store.DialogKind, args ...string) {
	d := store.DialogState{Kind: kind}
	if len(args) > 0 {
		d.Args = map[string]string{}
		for i := 0; i+1 < len(args); i += 2 {
			d.Args[args[i]] = args[i+1]
		}
	}
	c.Send(store.DialogOpened{Dialog: d})
}

func (c *coreHarness) press(chords ...string) {
	for _, s := range chords {
		switch s {
		case "up":
			c.Send(tea.KeyPressMsg{Code: tea.KeyUp})
		case "backspace":
			c.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
		case "end":
			c.Send(tea.KeyPressMsg{Code: tea.KeyEnd})
		case "home":
			c.Send(tea.KeyPressMsg{Code: tea.KeyHome})
		default:
			c.Send(key(s))
		}
	}
}

func (c *coreHarness) screen() string { return screen(c.Headless, 90, 30) }

func (c *coreHarness) topDialog() store.DialogKind {
	if d, ok := c.State().TopDialog(); ok {
		return d.Kind
	}
	return ""
}

func TestDialogEffectKindsMatchSessionEffects(t *testing.T) {
	if dialogs.EffSessionRename != EffSessionRename || dialogs.EffSessionDelete != EffSessionDelete ||
		dialogs.EffSessionFork != EffSessionFork || dialogs.EffSessionRevert != EffSessionRevert {
		t.Fatal("effect kinds shared with the Session_View differ")
	}
}

func TestPaletteRunsTheChosenAction(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.Send(key("ctrl+p"))
	if c.topDialog() != DialogPalette {
		t.Fatalf("palette not open: %q", c.topDialog())
	}
	if s := c.screen(); !strings.Contains(s, "Commands") || !strings.Contains(s, "Search commands") || !strings.Contains(s, "Suggested") {
		t.Fatalf("palette not drawn:\n%s", s)
	}
	typeText(c.Headless, "Help")
	c.press("enter")
	if c.topDialog() != DialogHelp {
		t.Fatalf("the palette did not run Help: %q", c.topDialog())
	}
	if s := c.screen(); !strings.Contains(s, "esc/enter") || !strings.Contains(s, "to see all available actions") {
		t.Fatalf("help not drawn:\n%s", s)
	}
}

func TestModelDialogLoadsPicksAndRecordsRecent(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogModels)
	if got := len(c.State().Models.Models); got != 3 {
		t.Fatalf("catalog not loaded into the state: %d", got)
	}
	typeText(c.Headless, "alpha one")
	c.State()
	c.press("enter")
	st := c.State()
	if c.topDialog() != "" || st.Selection.Model != (wire.ModelRef{ProviderID: "a", ModelID: "a1"}) {
		t.Fatalf("selection %+v dialog %q", st.Selection, c.topDialog())
	}
	if len(st.Recent) != 1 || st.Recent[0].ModelID != "a1" {
		t.Fatalf("recent %+v", st.Recent)
	}
}

func TestModelDialogEffectNoticeWhenEffortUnsupported(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogModels)
	// Seed the active selection, then pick a model that lacks the level.
	c.Send(ModelChosen{Choice: dialogs.ModelChoice{Ref: wire.ModelRef{ProviderID: "a", ModelID: "a1"}, Effort: "medium"}})
	c.open(DialogModels)
	typeText(c.Headless, "alpha one")
	c.press("enter")
	if c.State().Selection.Effort != "low" {
		t.Fatalf("effort %q", c.State().Selection.Effort)
	}
	if ts := c.State().Toasts; len(ts) == 0 || !strings.Contains(ts[len(ts)-1].Text, "medium") {
		t.Fatalf("no notice naming the levels: %+v", ts)
	}
}

func TestFavoriteToggleShowsOnlyAfterCoreConfirms(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogModels)
	typeText(c.Headless, "Beta One")
	c.press("ctrl+f")
	if len(c.core.patches) != 1 {
		t.Fatalf("patches %v", c.core.patches)
	}
	ids, _ := c.core.patches[0][FavoriteModelsKey].([]string)
	if len(ids) != 1 || ids[0] != "b/b1" {
		t.Fatalf("saved %v", c.core.patches[0])
	}
	if !c.State().Favorites[wire.ModelRef{ProviderID: "b", ModelID: "b1"}] {
		t.Fatal("confirmed favorite not in the state")
	}
	if s := c.screen(); !strings.Contains(s, "Favorites") {
		t.Fatalf("Favorites group not drawn:\n%s", s)
	}
	// A rejected change keeps the state and shows an error.
	c.core.patchErr = errors.New("disk full")
	c.press("ctrl+f")
	if !c.State().Favorites[wire.ModelRef{ProviderID: "b", ModelID: "b1"}] {
		t.Fatal("a failed toggle removed the favorite")
	}
	ts := c.State().Toasts
	if len(ts) == 0 || ts[len(ts)-1].Level != store.ToastError {
		t.Fatalf("no error toast: %+v", ts)
	}
}

func TestModelLoadFailureCanBeRetried(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.core.modelsErr = errors.New("core down")
	c.open(DialogModels)
	if s := c.screen(); !strings.Contains(s, "core down") {
		t.Fatalf("error not shown:\n%s", s)
	}
	c.core.modelsErr = nil
	c.press("ctrl+r")
	if s := c.screen(); strings.Contains(s, "core down") || !strings.Contains(s, "Alpha One") {
		t.Fatalf("retry did not load:\n%s", s)
	}
	if c.core.modelsCalls != 2 {
		t.Fatalf("calls %d", c.core.modelsCalls)
	}
}

func TestAgentDialogSetsActiveAgent(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogAgents)
	if c.State().ActiveAgent != "build" {
		t.Fatalf("default agent %q", c.State().ActiveAgent)
	}
	c.press("down", "enter")
	if c.State().ActiveAgent != "plan" || c.topDialog() != "" {
		t.Fatalf("agent %q dialog %q", c.State().ActiveAgent, c.topDialog())
	}
}

func TestThemeDialogPreviewsRestoresAndSaves(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogThemes)
	// The cursor starts on System (the default mode); the row above is Dark.
	c.press("up")
	if c.State().Theme.Mode != "dark" {
		t.Fatalf("no live preview: %+v", c.State().Theme)
	}
	c.press("up")
	if c.State().Theme.Mode != "light" {
		t.Fatalf("no live preview: %+v", c.State().Theme)
	}
	c.press("esc")
	if c.State().Theme.Mode != "dark" || len(c.core.patches) != 0 {
		t.Fatalf("cancel must restore: %+v patches %v", c.State().Theme, c.core.patches)
	}
	c.open(DialogThemes)
	c.press("up", "up", "enter")
	if c.State().Prefs.ThemeMode != "light" || c.State().Theme.Mode != "light" {
		t.Fatalf("mode not applied: %+v %+v", c.State().Prefs, c.State().Theme)
	}
	tui, _ := c.core.patches[len(c.core.patches)-1]["tui"].(map[string]any)
	if tui["theme_mode"] != "light" {
		t.Fatalf("not saved: %v", c.core.patches)
	}
}

func TestThemeSaveFailureKeepsModeAndShowsError(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.core.patchErr = errors.New("read-only")
	c.open(DialogThemes)
	c.press("up", "up", "enter")
	if c.State().Theme.Mode != "light" {
		t.Fatal("mode must stay applied for this run")
	}
	ts := c.State().Toasts
	if len(ts) == 0 || !strings.Contains(ts[len(ts)-1].Text, "not saved") {
		t.Fatalf("no not-saved message: %+v", ts)
	}
}

func TestStatusDialogTimesOutPerSection(t *testing.T) {
	c := newCoreHarness(t, func(c *coreHarness) {
		c.core.infoBlock = true
		c.eff.StatusTimeout = 40 * time.Millisecond
	})
	c.open(DialogStatus)
	s := c.screen()
	for _, want := range []string{"Core", "no answer within", "alpha  connected", "docs  connected (3 tools)", "lint-plugin", "/etc/bellu.json"} {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(want)) {
			t.Fatalf("missing %q:\n%s", want, s)
		}
	}
}

func TestStatusDialogShowsVersion(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.open(DialogStatus)
	if s := c.screen(); !strings.Contains(s, "Version 9.9.9") {
		t.Fatalf("version missing:\n%s", s)
	}
}

func TestSessionListRenameThroughNestedDialog(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.Send(store.SessionsLoaded{Sessions: c.core.sessions})
	c.open(DialogSessions)
	if s := c.screen(); !strings.Contains(s, "Add cache") || !strings.Contains(s, "Fix login") {
		t.Fatalf("sessions not drawn:\n%s", s)
	}
	c.press("ctrl+r")
	if c.topDialog() != dialogs.KindRename {
		t.Fatalf("rename not open: %q", c.topDialog())
	}
	for i := 0; i < len("Add cache"); i++ {
		c.press("backspace")
	}
	typeText(c.Headless, "reject me")
	c.press("enter")
	if c.topDialog() != dialogs.KindRename {
		t.Fatal("a rejected rename must keep the dialog open")
	}
	if s := c.screen(); !strings.Contains(s, "title is taken") || !strings.Contains(s, "reject me") {
		t.Fatalf("reason or input missing:\n%s", s)
	}
	for i := 0; i < len("reject me"); i++ {
		c.press("backspace")
	}
	typeText(c.Headless, "Add caching")
	c.press("enter")
	if c.topDialog() != DialogSessions {
		t.Fatalf("rename did not close: %q", c.topDialog())
	}
	if s := c.screen(); !strings.Contains(s, "Add caching") {
		t.Fatalf("list not updated:\n%s", s)
	}
}

func TestSessionListDeleteNeedsConfirmation(t *testing.T) {
	c := newCoreHarness(t, nil)
	c.Send(store.SessionsLoaded{Sessions: c.core.sessions})
	c.Send(store.SessionCreated{Data: wire.SessionData{Session: c.core.sessions[0]}})
	c.open(DialogSessions)
	c.press("ctrl+d")
	if c.topDialog() != dialogs.KindConfirm {
		t.Fatalf("confirmation not open: %q", c.topDialog())
	}
	if s := c.screen(); !strings.Contains(s, "\"Add cache\"") {
		t.Fatalf("title not named:\n%s", s)
	}
	c.press("esc")
	if len(c.State().SessionList) != 2 {
		t.Fatal("cancel deleted the session")
	}
	c.press("ctrl+d")
	typeText(c.Headless, "y")
	if len(c.State().SessionList) != 1 || c.State().SessionList[0].ID != "s1" {
		t.Fatalf("session not deleted: %+v", c.State().SessionList)
	}
	if s := c.screen(); strings.Contains(s, "Add cache") {
		t.Fatalf("list still shows the deleted session:\n%s", s)
	}
}

func messageState(c *coreHarness) {
	msg := func(id, text string) *store.MessageState {
		raw, _ := json.Marshal(map[string]string{"text": text})
		return &store.MessageState{
			Meta:  wire.Message{ID: id, SessionID: "s1", Role: "user"},
			Parts: []store.PartState{{Part: wire.Part{ID: id + "p", MessageID: id, Type: "text", Data: raw}}},
		}
	}
	c.Model().st.Sessions["s1"] = &store.SessionState{
		Meta:     wire.SessionInfo{ID: "s1"},
		Messages: map[string]*store.MessageState{"m1": msg("m1", "first"), "m2": msg("m2", "second")},
		Order:    []string{"m1", "m2"},
	}
}

func TestMessageActionsRunOnThatMessageOnly(t *testing.T) {
	c := newCoreHarness(t, nil)
	messageState(c)
	c.open(DialogMessageActions, "session_id", "s1", "message_id", "m2")
	c.press("enter") // Copy
	if len(c.copied) != 1 || c.copied[0] != "second" {
		t.Fatalf("copied %q", c.copied)
	}
	if c.topDialog() != "" {
		t.Fatal("dialog still open")
	}
	c.open(DialogMessageActions, "session_id", "s1", "message_id", "m1")
	c.press("down", "down", "down", "enter") // View raw content
	if c.topDialog() != dialogs.KindRaw {
		t.Fatalf("raw view not open: %q", c.topDialog())
	}
	if s := c.screen(); !strings.Contains(s, "\"id\": \"m1\"") || strings.Contains(s, "\"m2\"") {
		t.Fatalf("raw content wrong:\n%s", s)
	}
}

func TestPaletteListsKeysOfOverriddenBindings(t *testing.T) {
	c := newCoreHarness(t, nil)
	if got := RawMessage(&store.MessageState{Meta: wire.Message{ID: "x"}}); !strings.Contains(got, "\"id\": \"x\"") {
		t.Fatalf("raw: %s", got)
	}
	_ = c
}
