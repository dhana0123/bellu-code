package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
	"pgregory.net/rapid"
)

type shellHarness struct {
	*coreHarness
	rec    *recorder
	opened []string
	copied []string
	openOK bool
}

func newShell(t *testing.T, o Options) *shellHarness {
	t.Helper()
	s := &shellHarness{coreHarness: newCoreHarness(t, nil), rec: &recorder{}, openOK: true}
	RegisterShellEffects(s.runner, ShellEffects{
		Open: func(u string) error {
			s.opened = append(s.opened, u)
			if !s.openOK {
				return errors.New("no browser")
			}
			return nil
		},
		Copy: func(text string) error { s.copied = append(s.copied, text); return nil },
	})
	RegisterExtendedDialogs(NewRegistry(), s.runner, ExtendedDialogs{Stash: statefiles.NewMemory()})
	reg := NewRegistry()
	reg.Route(store.RouteHome, s.rec)
	reg.Route(store.RouteSession, s.rec)
	o.Registry, o.Runner = reg, s.runner
	if o.Prefs.Keybindings == nil {
		o.Prefs = prefs.Default()
	}
	s.Headless = NewHeadless(o, 100, 30)
	return s
}

func (s *shellHarness) toasts() string {
	var b strings.Builder
	for _, t := range s.State().Toasts {
		b.WriteString(t.Text + "\n")
	}
	return b.String()
}

func (s *shellHarness) openSessions(ids ...string) {
	for _, id := range ids {
		s.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}})
	}
}

func TestTabsOpenFromRoutesAndStrip(t *testing.T) {
	s := newShell(t, Options{})
	s.openSessions("a", "b", "c")
	if got := s.Model().Tabs(); len(got.Items) != 3 || got.Active != 2 {
		t.Fatalf("tabs = %+v", got)
	}
	if scr := screen(s.Headless, 100, 30); !strings.Contains(scr, "1 a") || !strings.Contains(scr, "[3 c]") {
		t.Fatalf("strip missing:\n%s", scr)
	}
	s.SendAll(RunAction{keys.ActTabPrev}, RunAction{keys.ActTabPrev}, RunAction{keys.ActTabPrev})
	if r := s.State().Route; r.SessionID != "c" {
		t.Fatalf("prev wraps to c, route = %+v", r)
	}
	s.SendAll(RunAction{keys.ActTabNext})
	if s.State().Route.SessionID != "a" {
		t.Fatalf("next wraps to a, route = %+v", s.State().Route)
	}
}

func TestTabSlotByLeaderDigit(t *testing.T) {
	s := newShell(t, Options{})
	s.openSessions("a", "b")
	s.SendAll(key("ctrl+x"), key("1"))
	if s.State().Route.SessionID != "a" {
		t.Fatalf("leader 1 -> %+v", s.State().Route)
	}
	s.SendAll(key("ctrl+x"), key("7"))
	if s.State().Route.SessionID != "a" || !strings.Contains(s.toasts(), "No tab 7") {
		t.Fatalf("missing slot: route %+v toasts %q", s.State().Route, s.toasts())
	}
}

func TestTabCloseReopenAndHome(t *testing.T) {
	s := newShell(t, Options{})
	s.openSessions("a", "b")
	s.SendAll(RunAction{keys.ActTabPrev}) // a
	s.SendAll(RunAction{keys.ActTabClose})
	if s.State().Route.SessionID != "b" {
		t.Fatalf("right neighbour not activated: %+v", s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabClose})
	if s.State().Route.Kind != store.RouteHome {
		t.Fatalf("no tab left should open Home: %+v", s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabReopen})
	if s.State().Route.SessionID != "b" {
		t.Fatalf("reopen restores last closed: %+v", s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabReopen})
	if s.State().Route.SessionID != "a" {
		t.Fatalf("second reopen: %+v", s.State().Route)
	}
	s.SendAll(RunAction{keys.ActTabReopen})
	if !strings.Contains(s.toasts(), "No closed tab") {
		t.Fatalf("toasts %q", s.toasts())
	}
}

func TestTabsClosedStackIsBounded(t *testing.T) {
	tb := NewTabs()
	for i := 0; i < 15; i++ {
		tb.Open(string(rune('a' + i)))
		tb.Close()
	}
	if len(tb.Closed) != MaxClosedTabs || tb.Active != -1 {
		t.Fatalf("closed = %v active = %d", tb.Closed, tb.Active)
	}
}

// Feature: bellu-code-tui, tab slot mapping and closing keep Active in range.
// **Validates: Requirements 20.36, 20.37, 20.39, 20.40**
func TestTabsPropertyInvariants(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 20).Draw(rt, "n")
		tb := NewTabs()
		for i := 0; i < n; i++ {
			tb.Open(string(rune('A' + i)))
		}
		d := rapid.IntRange(1, 9).Draw(rt, "digit")
		before := tb.Active
		id, ok := tb.Slot(d)
		if ok != (d <= n) || (ok && id != string(rune('A'+d-1))) {
			rt.Fatalf("slot %d of %d = %q %v", d, n, id, ok)
		}
		if !tb.Activate(d) && tb.Active != before {
			rt.Fatal("failed activation moved the active tab")
		}
		active := tb.ActiveID()
		closed, _ := tb.Close()
		if closed != active {
			rt.Fatalf("closed %q, active was %q", closed, active)
		}
		if len(tb.Items) > 0 && (tb.Active < 0 || tb.Active >= len(tb.Items)) {
			rt.Fatalf("active %d out of range %d", tb.Active, len(tb.Items))
		}
		if got, ok := tb.Reopen(); !ok || got != closed || tb.ActiveID() != closed {
			rt.Fatalf("reopen = %q %v, want %q", got, ok, closed)
		}
	})
}

func TestTitleFollowsRouteAndToggleRestores(t *testing.T) {
	s := newShell(t, Options{Init: func(st *store.State) {
		st.Sessions["a"] = &store.SessionState{Meta: wire.SessionInfo{ID: "a", Title: "Fix the bug"}}
	}})
	if got := s.Model().Title(); got != "Bellu Code" {
		t.Fatalf("home title = %q", got)
	}
	s.openSessions("a")
	if got := s.Model().Title(); got != "Bellu Code | Fix the bug" {
		t.Fatalf("session title = %q", got)
	}
	if !s.Model().TitlePushed() {
		t.Fatal("launch title not saved")
	}
	s.SendAll(RunAction{keys.ActTitleToggle})
	if s.Model().TitlePushed() || s.Model().Title() != "" || s.State().Prefs.TerminalTitle {
		t.Fatal("disabling must restore the launch title and stop updates")
	}
	if p := s.core.patches; len(p) == 0 || p[len(p)-1]["tui"].(map[string]any)["terminal_title"] != false {
		t.Fatalf("choice not saved: %v", p)
	}
	s.SendAll(RunAction{keys.ActHome})
	if s.Model().Title() != "" {
		t.Fatal("disabled titles must not update")
	}
}

func TestTitleSequences(t *testing.T) {
	long := strings.Repeat("x", 200) + "\x1b]0;evil"
	got := term.Title(long)
	if n := len([]rune(got)); n != term.MaxTitleRunes || strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("title %q (%d runes)", got, n)
	}
	if term.SetTitleSeq("Bellu Code") != "\x1b]0;Bellu Code\x07" {
		t.Fatal("OSC 0 sequence")
	}
}

func TestSuspendPlatforms(t *testing.T) {
	s := newShell(t, Options{GOOS: "windows"})
	s.SendAll(RunAction{keys.ActSuspend})
	if !strings.Contains(s.toasts(), "Suspend is not available") || s.Model().Quitting() {
		t.Fatalf("toasts %q", s.toasts())
	}
	u := newShell(t, Options{GOOS: "linux"})
	u.SendAll(RunAction{keys.ActSuspend})
	if strings.Contains(u.toasts(), "not available") {
		t.Fatalf("linux must suspend, toasts %q", u.toasts())
	}
	u.Model().frame = "stale"
	u.Send(tea.ResumeMsg{})
	if f := u.View(); f == "stale" || !strings.Contains(f, "recorder") {
		t.Fatalf("resume did not redraw:\n%s", f)
	}
}

func TestOpenDocsSuccessFallbackAndOverride(t *testing.T) {
	s := newShell(t, Options{Getenv: func(k string) string {
		if k == DocsURLEnv {
			return "https://docs.example.test/x"
		}
		return ""
	}})
	s.SendAll(RunAction{keys.ActOpenDocs})
	if len(s.opened) != 1 || s.opened[0] != "https://docs.example.test/x" || s.toasts() != "" {
		t.Fatalf("opened %v toasts %q", s.opened, s.toasts())
	}
	f := newShell(t, Options{})
	f.openOK = false
	f.SendAll(RunAction{keys.ActOpenDocs})
	if !strings.Contains(f.toasts(), DocsURL) || len(f.copied) != 1 || f.copied[0] != DocsURL {
		t.Fatalf("fallback: toasts %q copied %v", f.toasts(), f.copied)
	}
}

func TestOpenURLUsesPlatformOpener(t *testing.T) {
	for goos, want := range map[string]string{"linux": "xdg-open", "darwin": "open", "windows": "cmd"} {
		var got string
		err := term.OpenURL(term.OpenEnv{GOOS: goos,
			LookPath: func(n string) (string, error) { return n, nil },
			Run:      func(_ context.Context, n string, _ []string) error { got = n; return nil }}, "https://x.test/")
		if err != nil || got != want {
			t.Errorf("%s: opener %q err %v", goos, got, err)
		}
	}
	if term.OpenURL(term.OpenEnv{GOOS: "linux", LookPath: func(string) (string, error) { return "", errors.New("no") }}, "https://x.test/") == nil {
		t.Error("missing opener must fail")
	}
	if term.OpenURL(term.OpenEnv{GOOS: "linux"}, "file:///etc/passwd") == nil {
		t.Error("non-http URL must be refused")
	}
}

func favState(st *store.State) {
	for _, id := range []string{"m1", "m2", "m3"} {
		st.Models.Models = append(st.Models.Models, wire.ModelEntry{ProviderID: "p", ModelID: id})
	}
	st.Selection.Model = wire.ModelRef{ProviderID: "p", ModelID: "m1"}
}

func TestFavoriteCyclingWrapsAndWarns(t *testing.T) {
	s := newShell(t, Options{Init: func(st *store.State) {
		favState(st)
		st.Favorites[wire.ModelRef{ProviderID: "p", ModelID: "m1"}] = true
	}})
	s.SendAll(RunAction{keys.ActFavoriteNext})
	if s.State().Selection.Model.ModelID != "m1" || !strings.Contains(s.toasts(), "Fewer than 2 favorite") {
		t.Fatalf("one favorite: sel %v toasts %q", s.State().Selection, s.toasts())
	}
	g := newShell(t, Options{Init: func(st *store.State) {
		favState(st)
		st.Favorites[wire.ModelRef{ProviderID: "p", ModelID: "m1"}] = true
		st.Favorites[wire.ModelRef{ProviderID: "p", ModelID: "m3"}] = true
	}})
	g.SendAll(RunAction{keys.ActFavoriteNext})
	if g.State().Selection.Model.ModelID != "m3" {
		t.Fatalf("next = %v", g.State().Selection)
	}
	g.SendAll(RunAction{keys.ActFavoriteNext})
	if g.State().Selection.Model.ModelID != "m1" {
		t.Fatalf("wrap = %v", g.State().Selection)
	}
	g.SendAll(RunAction{keys.ActFavoritePrev})
	if g.State().Selection.Model.ModelID != "m3" {
		t.Fatalf("prev wraps = %v", g.State().Selection)
	}
}

func TestThemeModeToggleSavesAndKeepsModeOnFailure(t *testing.T) {
	s := newShell(t, Options{})
	s.SendAll(RunAction{keys.ActThemeModeToggle})
	if s.State().Theme.Mode != "light" || s.State().Prefs.ThemeMode != "light" {
		t.Fatalf("mode = %q", s.State().Theme.Mode)
	}
	if p := s.core.patches; len(p) != 1 || p[0]["tui"].(map[string]any)["theme_mode"] != "light" {
		t.Fatalf("patches %v", p)
	}
	s.core.patchErr = errors.New("disk full")
	s.SendAll(RunAction{keys.ActThemeModeToggle})
	if s.State().Theme.Mode != "dark" || !strings.Contains(s.toasts(), "disk full") {
		t.Fatalf("failure: mode %q toasts %q", s.State().Theme.Mode, s.toasts())
	}
}

func TestStashPushClearsComposer(t *testing.T) {
	s := newShell(t, Options{})
	s.SendAll(RunAction{keys.ActStashPush})
	if !strings.Contains(s.toasts(), "Nothing to stash") {
		t.Fatalf("toasts %q", s.toasts())
	}
	s.Model().Composer().SetText("later")
	s.SendAll(RunAction{keys.ActStashPush})
	if s.Model().Composer().Text() != "" || !strings.Contains(s.toasts(), "stashed") {
		t.Fatalf("text %q toasts %q", s.Model().Composer().Text(), s.toasts())
	}
}

func TestMissingDirectoryScreen(t *testing.T) {
	s := newShell(t, Options{Init: func(st *store.State) {
		st.Sessions["gone"] = &store.SessionState{Meta: wire.SessionInfo{ID: "gone", Directory: "/no/such/dir", DirectoryMissing: true}}
	}})
	s.openSessions("gone")
	scr := screen(s.Headless, 100, 30)
	if !strings.Contains(scr, "/no/such/dir") || !strings.Contains(scr, "Working directory not found") || strings.Contains(scr, "recorder") {
		t.Fatalf("screen:\n%s", scr)
	}
	s.SendAll(tea.KeyPressMsg{Code: 'x', Text: "x"}, RunAction{keys.ActNewline})
	if len(s.rec.actions) != 0 || len(s.rec.forwarded) != 0 {
		t.Fatalf("view got input: %v %v", s.rec.actions, s.rec.forwarded)
	}
	s.SendAll(RunAction{keys.ActSubmit}) // Enter leaves the screen; no prompt is sent
	if s.State().Route.Kind != store.RouteHome || len(s.rec.actions) != 0 {
		t.Fatalf("submit: route %+v actions %v", s.State().Route, s.rec.actions)
	}
	s.openSessions("gone")
	s.SendAll(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if s.State().Route.Page != PageProjects {
		t.Fatalf("p opens projects: %+v", s.State().Route)
	}
	s.openSessions("gone")
	s.SendAll(tea.KeyPressMsg{Code: 'h', Text: "h"})
	if s.State().Route.Kind != store.RouteHome {
		t.Fatalf("h goes home: %+v", s.State().Route)
	}
}

func TestEveryRegisteredActionHasAHandler(t *testing.T) {
	listed := map[keys.Action]bool{}
	for _, a := range ViewActions {
		listed[a] = true
	}
	for _, a := range KeyMachineActions {
		listed[a] = true
	}
	// app.copy copies the terminal selection; the terminal does it, not the TUI.
	listed[keys.ActCopy] = true
	for _, in := range keys.Registry() {
		if !ActionHandled(in.Action) && !listed[in.Action] {
			t.Errorf("action %s has no root handler and is not listed as view-handled", in.Action)
		}
	}
}
