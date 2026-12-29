package app

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"fmt"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// fakeDialogAPI is an in-memory Core for the dialogs.
type fakeDialogAPI struct {
	mu        sync.Mutex
	down      bool // every call fails as unreachable
	rules     []api.PermissionRule
	failRules bool
	providers []wire.ProviderEntry
	models    []wire.ModelEntry
	keys      map[string]string
	keyErr    error
	loginErr  error
	polls     []string // poll results in order; the last repeats
	pollCalls int
	started   int
	commands  []api.CommandInfo
	files     []string
	onPoll    func(n int)
}

func (f *fakeDialogAPI) unreachable() error {
	if f.down {
		return errors.New("dial tcp 127.0.0.1:1: connection refused")
	}
	return nil
}

func (f *fakeDialogAPI) PermissionRules(context.Context, string) ([]api.PermissionRule, error) {
	return append([]api.PermissionRule(nil), f.rules...), f.unreachable()
}

func (f *fakeDialogAPI) CreateRule(_ context.Context, in api.CreateRule) (api.PermissionRule, error) {
	if f.failRules {
		return api.PermissionRule{}, &api.APIError{Status: 400, Message: "pattern is invalid"}
	}
	r := api.PermissionRule{ID: fmt.Sprintf("r%d", len(f.rules)+1), Tool: in.Tool, Pattern: in.Pattern, ProjectID: in.ProjectID}
	f.rules = append(f.rules, r)
	return r, nil
}

func (f *fakeDialogAPI) UpdateRule(_ context.Context, id string, in api.UpdateRule) (api.PermissionRule, error) {
	return api.PermissionRule{}, errors.New("unused")
}

func (f *fakeDialogAPI) DeleteRule(_ context.Context, id string) error {
	if f.failRules {
		return &api.APIError{Status: 500, Message: "boom"}
	}
	for i, r := range f.rules {
		if r.ID == id {
			f.rules = append(f.rules[:i], f.rules[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeDialogAPI) Providers(context.Context) ([]wire.ProviderEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]wire.ProviderEntry(nil), f.providers...), f.unreachable()
}

func (f *fakeDialogAPI) ProviderAuth(_ context.Context, id string, c api.Credential) error {
	if err := f.unreachable(); err != nil {
		return err
	}
	if f.keyErr != nil {
		return f.keyErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys[id] = c.Key
	for i := range f.providers {
		if f.providers[i].ID == id {
			f.providers[i].HasCredentials = true
		}
	}
	f.models = append(f.models, wire.ModelEntry{ProviderID: id, ModelID: "m1", Name: "M1"})
	return nil
}

func (f *fakeDialogAPI) ProviderLogin(context.Context) (api.DeviceStart, error) {
	if err := f.unreachable(); err != nil {
		return api.DeviceStart{}, err
	}
	if f.loginErr != nil {
		return api.DeviceStart{}, f.loginErr
	}
	f.started++
	return api.DeviceStart{UserCode: "WXYZ-1234", VerificationURI: "https://intel.example/device", VerificationURIComplete: "https://intel.example/device?code=WXYZ-1234"}, nil
}

func (f *fakeDialogAPI) PollLogin(context.Context) (api.DevicePoll, error) {
	f.pollCalls++
	if f.onPoll != nil {
		f.onPoll(f.pollCalls)
	}
	if len(f.polls) == 0 {
		return api.DevicePoll{Result: "pending"}, nil
	}
	i := f.pollCalls - 1
	if i >= len(f.polls) {
		i = len(f.polls) - 1
	}
	if f.polls[i] == "error" {
		return api.DevicePoll{}, errors.New("502")
	}
	return api.DevicePoll{Result: f.polls[i]}, nil
}

func (f *fakeDialogAPI) Models(context.Context, string) ([]wire.ModelEntry, error) {
	return append([]wire.ModelEntry(nil), f.models...), f.unreachable()
}

func (f *fakeDialogAPI) Commands(context.Context, string) ([]api.CommandInfo, error) {
	return f.commands, f.unreachable()
}

func (f *fakeDialogAPI) FindFiles(_ context.Context, _, q string, limit int) ([]string, error) {
	return f.files, f.unreachable()
}

type dialogRig struct {
	h     *Headless
	api   *fakeDialogAPI
	eff   *DialogEffects
	clock time.Time
	slept []time.Duration
}

func newRig(t *testing.T) *dialogRig {
	t.Helper()
	dialogs.ForgetSecrets()
	t.Cleanup(dialogs.ForgetSecrets)
	f := &fakeDialogAPI{keys: map[string]string{}, providers: []wire.ProviderEntry{
		{ID: "acme", Name: "Acme AI"}, {ID: "beta", Name: "Beta Cloud", HasCredentials: true},
	}}
	rg := &dialogRig{api: f, clock: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)}
	reg := NewRegistry()
	r := &Runner{API: &fakeAPI{}}
	rg.eff = RegisterProviderDialogs(reg, r, f)
	rg.eff.Now = func() time.Time { return rg.clock }
	r.Sleep = func(context.Context, time.Duration) error { return context.Canceled } // toasts never expire
	rg.eff.Sleep = func(_ context.Context, d time.Duration) error {
		rg.slept = append(rg.slept, d)
		rg.clock = rg.clock.Add(d)
		return nil
	}
	rg.h = NewHeadless(Options{Registry: reg, Runner: r, Prefs: prefs.Default()}, 90, 28)
	return rg
}

func (rg *dialogRig) open(kind store.DialogKind) {
	rg.h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: kind}})
}

func (rg *dialogRig) topKind() store.DialogKind {
	d := rg.h.State().Dialogs
	if len(d) == 0 {
		return ""
	}
	return d[len(d)-1].Kind
}

func (rg *dialogRig) screen() string { return screen(rg.h, 90, 28) }

func hasToast(st store.State, sub string) bool {
	for _, tt := range st.Toasts {
		if strings.Contains(tt.Text, sub) {
			return true
		}
	}
	return false
}

func TestApprovalsDialogCreateAndFailure(t *testing.T) {
	rg := newRig(t)
	rg.api.rules = []api.PermissionRule{{ID: "r1", Tool: "bash", Pattern: "ls *"}}
	rg.open(DialogApprovals)
	if s := rg.screen(); !strings.Contains(s, "bash") {
		t.Fatalf("rules not listed:\n%s", s)
	}
	rg.h.Send(key("enter"))
	typeText(rg.h, "edit")
	rg.h.Send(key("enter"))
	typeText(rg.h, "src")
	rg.h.Send(key("enter"))
	if len(rg.api.rules) != 2 || !strings.Contains(rg.screen(), "edit") {
		t.Fatalf("create failed: %v\n%s", rg.api.rules, rg.screen())
	}
	rg.h.SendAll(tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeyUp}) // back to "+ New rule"
	// A rejected create keeps the dialog open and the list unchanged.
	rg.api.failRules = true
	rg.h.Send(key("enter"))
	typeText(rg.h, "web")
	rg.h.Send(key("enter"))
	typeText(rg.h, "[")
	rg.h.Send(key("enter"))
	s := rg.screen()
	if rg.topKind() != DialogApprovals || len(rg.api.rules) != 2 || !strings.Contains(s, "pattern is invalid") {
		t.Fatalf("failure not handled (top=%s):\n%s", rg.topKind(), s)
	}
}

func TestApprovalsUnreachableShowsAlert(t *testing.T) {
	rg := newRig(t)
	rg.api.down = true
	rg.open(DialogApprovals)
	if s := rg.screen(); !strings.Contains(s, "the Core is unreachable") {
		t.Fatalf("no unreachable message:\n%s", s)
	}
}

func TestProviderListShowsConnectedMarks(t *testing.T) {
	rg := newRig(t)
	rg.open(DialogProvider)
	s := rg.screen()
	for _, want := range []string{"Acme AI", "Beta Cloud", "not connected", "connected", "Sign in"} {
		if !strings.Contains(s, want) {
			t.Fatalf("%q missing:\n%s", want, s)
		}
	}
}

func TestProviderCredentialMaskedSavedAndModelsRefreshed(t *testing.T) {
	rg := newRig(t)
	rg.open(DialogProvider)
	rg.h.Send(key("enter")) // Acme AI
	if rg.topKind() != DialogProviderKey {
		t.Fatalf("top=%s\n%s", rg.topKind(), rg.screen())
	}
	const secret = "sk-live-0123456789abcdef"
	typeText(rg.h, secret)
	if s := rg.screen(); strings.Contains(s, "sk-live") || !strings.Contains(s, dialogs.Bullet) {
		t.Fatalf("credential visible:\n%s", s)
	}
	rg.h.Send(key("enter"))
	if rg.api.keys["acme"] != secret || len(rg.h.State().Dialogs) != 0 {
		t.Fatalf("not saved: %v dialogs=%d", rg.api.keys, len(rg.h.State().Dialogs))
	}
	st := rg.h.State()
	if len(st.Models.Models) != 1 || !st.Models.Providers[0].HasCredentials {
		t.Fatalf("catalog not refreshed: %+v", st.Models)
	}
	if strings.Contains(rg.screen(), secret) {
		t.Fatal("credential on screen")
	}
}

func TestProviderCredentialUnreachableKeepsInput(t *testing.T) {
	rg := newRig(t)
	rg.open(DialogProvider)
	rg.h.Send(key("enter"))
	rg.api.down = true
	typeText(rg.h, "abcdefghijklmnop")
	rg.h.Send(key("enter"))
	s := rg.screen()
	if rg.topKind() != DialogProviderKey || !strings.Contains(s, "the Core is unreachable") || !strings.Contains(s, strings.Repeat(dialogs.Bullet, 16)) {
		t.Fatalf("input not kept (top=%s):\n%s", rg.topKind(), s)
	}
	if strings.Contains(s, "abcdefghijklmnop") {
		t.Fatal("credential leaked")
	}
	rg.api.down = false
	rg.h.Send(key("enter"))
	if rg.api.keys["acme"] != "abcdefghijklmnop" || len(rg.h.State().Dialogs) != 0 {
		t.Fatal("retry did not save")
	}
}

func TestProviderCredentialRejectionIsRedacted(t *testing.T) {
	rg := newRig(t)
	rg.api.keyErr = &api.APIError{Status: 400, Message: "key zzzz-secret-1234 is not valid"}
	rg.open(DialogProvider)
	rg.h.Send(key("enter"))
	typeText(rg.h, "zzzz-secret-1234")
	rg.h.Send(key("enter"))
	if s := rg.screen(); strings.Contains(s, "zzzz-secret-1234") || !strings.Contains(s, "not valid") {
		t.Fatalf("not redacted:\n%s", s)
	}
}

func startLogin(rg *dialogRig) {
	rg.open(DialogProvider)
	rg.h.Send(typedKey("Sign"))
	rg.h.Send(key("enter"))
}

func TestLoginShowsURLCodeAndCompletes(t *testing.T) {
	rg := newRig(t)
	rg.api.polls = []string{"pending", "pending", "connected"}
	rg.api.onPoll = func(n int) {}
	// Effects run inline, so the whole poll loop finishes in startLogin.
	startLogin(rg)
	if rg.api.started != 1 || rg.api.pollCalls != 3 {
		t.Fatalf("started=%d polls=%d", rg.api.started, rg.api.pollCalls)
	}
	for _, d := range rg.slept {
		if d != 2*time.Second {
			t.Fatalf("poll interval %v", d)
		}
	}
	if len(rg.slept) != 3 || len(rg.h.State().Dialogs) != 0 || !hasToast(rg.h.State(), "Connected to Bellu Intel") {
		t.Fatalf("slept=%v dialogs=%v toasts=%v", rg.slept, rg.h.State().Dialogs, rg.h.State().Toasts)
	}
	if len(rg.h.State().Models.Providers) != 2 {
		t.Fatal("catalog not refreshed after login")
	}
}

func TestLoginPromptDisplaysURLAndCodeWhilePolling(t *testing.T) {
	rg := newRig(t)
	var shown string
	rg.api.onPoll = func(n int) {
		if n == 1 {
			live := rg.h.Model().live
			shown = strings.Join(live[len(live)-1].Dialog.Render(80, 20), "\n")
		}
	}
	rg.api.polls = []string{"connected"}
	startLogin(rg)
	if !strings.Contains(shown, "https://intel.example/device?code=WXYZ-1234") || !strings.Contains(shown, "WXYZ-1234") {
		t.Fatalf("url or code not shown while polling:\n%s", shown)
	}
}

func TestLoginFailureOffersRetryThatSucceeds(t *testing.T) {
	rg := newRig(t)
	rg.api.polls = []string{"denied"}
	startLogin(rg)
	if rg.topKind() != DialogProviderRetry || !strings.Contains(rg.screen(), "denied") {
		t.Fatalf("top=%s\n%s", rg.topKind(), rg.screen())
	}
	if hasToast(rg.h.State(), "Connected to Bellu Intel") {
		t.Fatal("failure marked connected")
	}
	rg.api.polls, rg.api.pollCalls = []string{"connected"}, 0
	rg.h.Send(key("enter")) // retry
	if rg.api.started != 2 || len(rg.h.State().Dialogs) != 0 {
		t.Fatalf("started=%d dialogs=%d", rg.api.started, len(rg.h.State().Dialogs))
	}
}

func TestLoginExpiredAndTimeout(t *testing.T) {
	rg := newRig(t)
	rg.api.polls = []string{"expired"}
	startLogin(rg)
	if !strings.Contains(rg.screen(), "expired") {
		t.Fatalf("\n%s", rg.screen())
	}
	// Timeout: always pending; the fake sleep advances the clock 2 s per poll.
	rg = newRig(t)
	startLogin(rg)
	if !strings.Contains(rg.screen(), "timed out") {
		t.Fatalf("\n%s", rg.screen())
	}
	if want := int(store.LoginTimeoutMS / store.LoginPollIntervalMS); rg.api.pollCalls < want-1 || rg.api.pollCalls > want {
		t.Fatalf("polls=%d want about %d", rg.api.pollCalls, want)
	}
}

func TestLoginCancelStopsPolling(t *testing.T) {
	rg := newRig(t)
	rg.api.onPoll = func(n int) {
		if n == 2 {
			rg.eff.CancelLogin()
		}
	}
	startLogin(rg)
	if rg.api.pollCalls != 2 || !strings.Contains(rg.screen(), "cancelled") {
		t.Fatalf("polls=%d\n%s", rg.api.pollCalls, rg.screen())
	}
}

func TestLoginEscOnPromptCancels(t *testing.T) {
	rg := newRig(t)
	rg.api.polls = []string{"error"} // keeps it going
	rg.api.onPoll = nil
	rg.eff.Sleep = func(_ context.Context, d time.Duration) error {
		if len(rg.h.State().Dialogs) > 0 && rg.topKind() == DialogProviderLogin {
			rg.h.Model().live[len(rg.h.Model().live)-1].Dialog.Key(typedEsc())
		}
		return nil
	}
	startLogin(rg)
	if !strings.Contains(rg.screen(), "cancelled") {
		t.Fatalf("\n%s", rg.screen())
	}
}

func TestLoginCoreUnreachableAtStart(t *testing.T) {
	rg := newRig(t)
	rg.open(DialogProvider)
	rg.api.down = true
	rg.h.Send(typedKey("Sign"))
	rg.h.Send(key("enter"))
	if rg.topKind() != DialogProviderRetry || !strings.Contains(rg.screen(), "the Core is unreachable") {
		t.Fatalf("top=%s\n%s", rg.topKind(), rg.screen())
	}
}

func TestLoginRepeatedPollErrorsFail(t *testing.T) {
	rg := newRig(t)
	rg.api.polls = []string{"error"}
	startLogin(rg)
	if rg.api.pollCalls != maxPollErrors || rg.topKind() != DialogProviderRetry {
		t.Fatalf("polls=%d top=%s", rg.api.pollCalls, rg.topKind())
	}
}

func TestProviderListUnreachableOffersRetry(t *testing.T) {
	rg := newRig(t)
	rg.api.down = true
	rg.open(DialogProvider)
	if s := rg.screen(); !strings.Contains(s, "the Core is unreachable") || !strings.Contains(s, "Retry loading providers") {
		t.Fatalf("\n%s", s)
	}
	rg.api.down = false
	rg.h.Send(key("enter"))
	if s := rg.screen(); !strings.Contains(s, "Acme AI") {
		t.Fatalf("retry did not reload:\n%s", s)
	}
}

func TestSearchDialogNavigatesAndInserts(t *testing.T) {
	rg := newRig(t)
	rg.api.commands = []api.CommandInfo{{Name: "init", Description: "Create notes"}}
	rg.h.Send(store.SessionsLoaded{Sessions: []wire.SessionInfo{{ID: "s1", Title: "Fix parser"}}})
	rg.open(DialogSearch)
	typeText(rg.h, "fix")
	if s := rg.screen(); !strings.Contains(s, "Sessions (1)") || !strings.Contains(s, "Fix parser") {
		t.Fatalf("\n%s", s)
	}
	rg.h.Send(key("enter"))
	if r := rg.h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s1" {
		t.Fatalf("route=%+v", r)
	}
	rg.open(DialogSearch)
	typeText(rg.h, "security b")
	rg.h.Send(key("enter"))
	if r := rg.h.State().Route; r.Kind != store.RoutePage || r.Page != "security-bom" {
		t.Fatalf("route=%+v", r)
	}
	rg.open(DialogSearch)
	typeText(rg.h, "init")
	rg.h.Send(key("enter"))
	if got := rg.h.Model().Composer().Text(); got != "/init " {
		t.Fatalf("composer=%q", got)
	}
	rg.open(DialogSearch)
	typeText(rg.h, "zzzz")
	if !strings.Contains(rg.screen(), "No results") {
		t.Fatalf("\n%s", rg.screen())
	}
}

func TestSearchFilesFromCoreInSession(t *testing.T) {
	rg := newRig(t)
	rg.api.files = []string{"cmd/main.go"}
	rg.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s9"}})
	rg.open(DialogSearch)
	typeText(rg.h, "main")
	if s := rg.screen(); !strings.Contains(s, "Files (1)") || !strings.Contains(s, "cmd/main.go") {
		t.Fatalf("\n%s", s)
	}
	rg.api.down = true
	typeText(rg.h, "x")
	if s := rg.screen(); !strings.Contains(s, "Files search failed") {
		t.Fatalf("\n%s", s)
	}
}

func typedKey(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(s)[0], Text: s} }

func typedEsc() dialogs.Key { return dialogs.Key{Chord: mustChord("esc")} }

func mustChord(s string) keys.Chord {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	return c
}
