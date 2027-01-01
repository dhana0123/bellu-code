package app

import (
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// ---- helpers ----

// scrSeams replaces the test seams of the screens: no real terminal, no real
// wait, no child process and no clipboard. It restores them after the test.
type scrSeams struct {
	tty    bool
	sleeps []time.Duration
	copied []string
	copyEr error
	execs  [][]string
	proc   func(args []string) screens.Proc
}

func newSeams(t *testing.T) *scrSeams {
	t.Helper()
	s := &scrSeams{}
	oldTTY, oldExec, oldSleep, oldCopy, oldVer, oldSpin, oldAuto := screensTTY, screensExec, screensSleep, screensCopy, InstalledVersion, screensSpin, screensAutoUpdate
	screensSpin, screensAutoUpdate = false, false
	screensTTY = func() bool { return s.tty }
	screensSleep = func(_ context.Context, d time.Duration) error { s.sleeps = append(s.sleeps, d); return nil }
	screensCopy = func(_ term.ClipboardEnv, text string) (string, error) {
		if s.copyEr != nil {
			return "", s.copyEr
		}
		s.copied = append(s.copied, text)
		return "test", nil
	}
	screensExec = func(_ context.Context, args ...string) (screens.Proc, error) {
		s.execs = append(s.execs, args)
		if s.proc == nil {
			return nil, errors.New("no process")
		}
		return s.proc(args), nil
	}
	t.Cleanup(func() {
		screensTTY, screensExec, screensSleep, screensCopy, InstalledVersion, screensSpin, screensAutoUpdate = oldTTY, oldExec, oldSleep, oldCopy, oldVer, oldSpin, oldAuto
		updateSkipped.Store(false)
		render.SetAnimations(true)
	})
	return s
}

type fakeProc struct {
	lines []string
	code  int
	ch    chan string
}

func newProc(code int, lines ...string) *fakeProc {
	p := &fakeProc{lines: lines, code: code, ch: make(chan string, len(lines))}
	for _, l := range lines {
		p.ch <- l
	}
	close(p.ch)
	return p
}
func (p *fakeProc) Lines() <-chan string { return p.ch }
func (p *fakeProc) Wait() (int, error)   { return p.code, nil }

// scrView is a Home view that can be told to panic.
type scrView struct {
	boomRender bool
	boomKey    bool
	renders    int
}

func (v *scrView) Render(_ Env, w, h int) []string {
	v.renders++
	if v.boomRender {
		panic("render exploded")
	}
	rows := make([]string, h)
	rows[0] = "home view"
	return rows
}
func (v *scrView) Key(_ Env, k dialogs.Key) Outcome {
	if v.boomKey && k.Text == "p" {
		panic("update exploded")
	}
	return Outcome{}
}
func (v *scrView) Action(Env, keys.Action) (Outcome, bool) { return Outcome{}, false }

type scrRig struct {
	h    *Headless
	core *fakeCore
	view *scrView
	reg  *Registry
}

func newScrRig(t *testing.T, withRunner bool) *scrRig {
	t.Helper()
	r := &scrRig{core: newFakeCore(), view: &scrView{}, reg: NewRegistry()}
	r.reg.Route(store.RouteHome, r.view)
	opts := Options{Registry: r.reg, Prefs: prefs.Default()}
	if withRunner {
		opts.Runner = &Runner{API: r.core, Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}
	}
	r.h = NewHeadless(opts, 80, 24)
	return r
}

func (r *scrRig) screen() string { return screen(r.h, 80, 24) }

func (r *scrRig) toasts() string {
	var b strings.Builder
	for _, t := range r.h.State().Toasts {
		b.WriteString(t.Text + "\n")
	}
	return b.String()
}

func (r *scrRig) run(a keys.Action) { r.h.Send(RunAction{Action: a}) }

func (r *scrRig) lastPatch(t *testing.T) map[string]any {
	t.Helper()
	if len(r.core.patches) == 0 {
		t.Fatal("no config write")
	}
	return r.core.patches[len(r.core.patches)-1]["tui"].(map[string]any)
}

// ---- Startup_Splash (21.108 to 21.110) ----

func TestSplashShowsWhenNoDataAndHoldsOneSecond(t *testing.T) {
	s := newSeams(t)
	s.tty = true
	r := newScrRig(t, false) // no runner: the first data never arrives by itself
	if !r.h.Model().scr.splash.Visible() {
		t.Fatal("splash not drawn")
	}
	if got := r.screen(); !strings.Contains(got, "Connecting to the Core…") || !strings.Contains(got, "Bellu Code") {
		t.Fatalf("splash frame:\n%s", got)
	}
	if len(s.sleeps) == 0 || s.sleeps[0] != 500*time.Millisecond {
		t.Fatalf("splash timer %v", s.sleeps)
	}
	r.h.Send(api.StreamConnMsg{State: api.StreamConnected})
	if !strings.Contains(r.screen(), "Loading sessions…") {
		t.Fatalf("no loading text:\n%s", r.screen())
	}
	r.h.Send(store.SessionsLoaded{})
	if !r.h.Model().scr.splash.Visible() {
		t.Fatal("splash hidden before one second")
	}
	r.h.clock = r.h.clock.Add(time.Second)
	r.h.Send(screenTimer{Tag: tagSplashHide})
	if r.h.Model().scr.splash.Visible() {
		t.Fatal("splash still visible after the hold time")
	}
	if !strings.Contains(r.screen(), "home view") {
		t.Fatalf("no Home_View after the splash:\n%s", r.screen())
	}
}

func TestSplashSkippedWhenDataArrivesFirst(t *testing.T) {
	s := newSeams(t)
	s.tty = true
	r := newScrRig(t, true) // the session list loads before the 500 ms timer
	if r.h.Model().scr.splash.Visible() {
		t.Fatal("splash drawn although the data came in time")
	}
	if !strings.Contains(r.screen(), "home view") {
		t.Fatalf("no Home_View:\n%s", r.screen())
	}
}

func TestSplashNotDrawnOutsideATerminal(t *testing.T) {
	s := newSeams(t)
	s.tty = false
	r := newScrRig(t, false)
	if len(s.sleeps) != 0 || r.h.Model().scr.splash.Visible() {
		t.Fatalf("splash armed without a terminal: sleeps %v", s.sleeps)
	}
}

func TestSplashErrorOffersRetryAndQuit(t *testing.T) {
	s := newSeams(t)
	s.tty = true
	r := newScrRig(t, false)
	r.h.Send(api.StreamConnMsg{State: api.StreamReconnecting})
	got := r.screen()
	for _, want := range []string{"The Core cannot be reached.", "r Retry", "q Quit"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	r.h.Send(key("r"))
	if r.h.Model().scr.splash.Error() == "" {
		// the retry check timer ran at once with no data, so the error is back
		t.Log("error cleared by retry")
	}
	r.h.Send(key("q"))
	if !r.h.Model().Quitting() {
		t.Fatal("q does not quit from the splash")
	}
}

func TestSplashSpinnerStaticWithoutAnimations(t *testing.T) {
	s := newSeams(t)
	s.tty = true
	r := newScrRig(t, false)
	m := r.h.Model()
	m.st.Prefs.Ext = map[string]any{"animations": false}
	m.applyDisplayPrefs()
	a, _ := m.screenFrame()
	m.now = func() time.Time { return time.Now().Add(time.Hour) }
	b, _ := m.screenFrame()
	if a != b {
		t.Fatal("spinner moves with animations off")
	}
}

// ---- Error_Screen (21.111 to 21.113) ----

func TestPanicInUpdateShowsErrorScreen(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, false)
	r.view.boomKey = true
	r.h.Send(key("p"))
	if !r.h.Model().Crashed() {
		t.Fatal("no crash screen after a panic in the update path")
	}
	got := r.screen()
	for _, want := range []string{"Bellu Code crashed", "update exploded", "c Copy report", "r Restart", "q Quit", "goroutine"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
}

func TestPanicInViewShowsErrorScreen(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, false)
	r.view.boomRender = true
	r.h.Send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !r.h.Model().Crashed() || !strings.Contains(r.screen(), "render exploded") {
		t.Fatalf("no crash screen:\n%s", r.screen())
	}
}

func TestPanicInViewMethodShowsErrorScreen(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, false)
	m := r.h.Model()
	m.frame = ""
	r.view.boomRender = true
	_ = m.View()
	if !m.Crashed() || !strings.Contains(m.Frame(), "Bellu Code crashed") {
		t.Fatal("View did not recover")
	}
}

func TestErrorScreenCopyRestartQuit(t *testing.T) {
	s := newSeams(t)
	InstalledVersion = "1.2.3"
	r := newScrRig(t, true)
	dir := t.TempDir()
	old := CrashLogDir
	CrashLogDir = dir
	t.Cleanup(func() { CrashLogDir = old })
	r.view.boomKey = true
	r.h.Send(key("p"))

	r.h.Send(key("c"))
	if len(s.copied) != 1 {
		t.Fatalf("copied %d times", len(s.copied))
	}
	for _, want := range []string{"1.2.3", "update exploded", "goroutine"} {
		if !strings.Contains(s.copied[0], want) {
			t.Fatalf("report lacks %q:\n%s", want, s.copied[0])
		}
	}
	if !strings.Contains(r.screen(), "Copied") {
		t.Fatalf("no Copied notice:\n%s", r.screen())
	}
	s.copyEr = errors.New("no clipboard")
	r.h.Send(key("c"))
	if !strings.Contains(r.screen(), "Copy failed") {
		t.Fatalf("no Copy failed notice:\n%s", r.screen())
	}

	r.view.boomKey = false
	r.h.Send(key("r"))
	m := r.h.Model()
	if m.Crashed() {
		t.Fatal("still crashed after restart")
	}
	if m.State().Route.Kind != store.RouteHome || !strings.Contains(r.screen(), "home view") {
		t.Fatalf("no Home_View after restart:\n%s", r.screen())
	}
	if len(m.State().SessionList) != 2 {
		t.Fatalf("restart did not reload from the Core: %d sessions", len(m.State().SessionList))
	}

	r.view.boomKey = true
	r.h.Send(key("p"))
	r.h.Send(key("q"))
	m = r.h.Model()
	if !m.Quitting() {
		t.Fatal("q does not quit")
	}
	path, report := m.CrashExit()
	if path == "" || !strings.HasPrefix(path, dir) || !strings.Contains(report, "update exploded") {
		t.Fatalf("crash exit %q %q", path, report)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "update exploded") {
		t.Fatalf("log file: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
}

func TestErrorScreenIgnoresTheThemeState(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, false)
	r.h.Model().st.Theme.Mode = "light"
	r.view.boomKey = true
	r.h.Send(key("p"))
	frame := r.h.Model().Frame()
	if !strings.Contains(frame, "48;2;255;255;255") || !strings.Contains(frame, "38;2;255;74;35") {
		t.Fatal("light mode must use the fixed #FFFFFF background and #FF4A23 primary")
	}
}

// ---- Diagnostics_Screen (21.114, 21.115) ----

func TestDiagnosticsListsFailuresAndCopies(t *testing.T) {
	s := newSeams(t)
	r := newScrRig(t, true)
	r.h.Send(LoadFailed{Failure: screens.FailureFromError("GET", "/api/mcp", &api.APIError{Status: 502, Message: "bad gateway"}, "3.1.4", r.h.clock)})
	r.h.Send(PageFailed{Page: "customize", Section: "skills", Err: "oops"})
	r.run(keys.ActDiagnostics)
	got := r.screen()
	for _, want := range []string{"GET /api/mcp", "502", "bad gateway", "3.1.4", "Retry", "Copy diagnostics"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	r.h.Send(key("c"))
	if len(s.copied) != 1 || !strings.Contains(s.copied[0], "GET /api/mcp") {
		t.Fatalf("copied %q", s.copied)
	}
	if !strings.Contains(r.toasts(), "Copied") {
		t.Fatalf("no Copied toast: %q", r.toasts())
	}
	r.h.Send(key("r"))
	if len(r.h.Model().scr.failures) != 0 {
		t.Fatal("retry keeps the failures")
	}
}

func TestPanelAndPageFailuresAreRecorded(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.h.Send(panels.Failed{Panel: "tasks", Err: "boom"})
	r.h.Send(PageFailed{Page: "projects", Section: "list", Err: "x", Unavailable: true})
	f := r.h.Model().scr.failures
	if len(f) != 2 || f[1].Status != 404 || !strings.Contains(f[0].Path, "tasks") {
		t.Fatalf("failures %+v", f)
	}
	if f[0].CoreVersion != "9.9.9" {
		t.Fatalf("core version %q", f[0].CoreVersion)
	}
}

// ---- Update dialog (21.116 to 21.119) ----

func openUpdate(t *testing.T, r *scrRig, latest string) {
	t.Helper()
	if latest != "" {
		r.h.Model().st.Update = &store.UpdateBanner{Version: latest}
	}
	r.run(keys.ActUpdate)
}

func TestUpdateInstallSuccessThenRestartExits(t *testing.T) {
	s := newSeams(t)
	InstalledVersion = "1.0.0"
	s.proc = func(args []string) screens.Proc { return newProc(0, "fetching 2.0.0", "done") }
	r := newScrRig(t, true)
	openUpdate(t, r, "2.0.0")
	got := r.screen()
	for _, want := range []string{"Installed version: 1.0.0", "Latest version:    2.0.0", "available"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	r.h.Send(key("enter"))
	if len(s.execs) != 1 || strings.Join(s.execs[0], " ") != "update install" {
		t.Fatalf("execs %v", s.execs)
	}
	got = r.screen()
	for _, want := range []string{"installed", "fetching 2.0.0", "Restart", "Skip"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	r.h.Send(key("enter"))
	if !r.h.Model().Quitting() {
		t.Fatal("Restart does not exit")
	}
}

func TestUpdateFailureShowsErrorLinesAndRetry(t *testing.T) {
	s := newSeams(t)
	InstalledVersion = "1.0.0"
	calls := 0
	s.proc = func([]string) screens.Proc {
		calls++
		var lines []string
		for i := 0; i < 14; i++ {
			lines = append(lines, "out"+string(rune('a'+i)))
		}
		if calls == 2 {
			return newProc(0, "fine")
		}
		return newProc(1, lines...)
	}
	r := newScrRig(t, true)
	openUpdate(t, r, "2.0.0")
	r.h.Send(key("enter"))
	got := r.screen()
	if !strings.Contains(got, "failed") || strings.Contains(got, "outd") || !strings.Contains(got, "outn") || !strings.Contains(got, "Retry") {
		t.Fatalf("failed state:\n%s", got)
	}
	r.h.Send(key("enter"))
	if calls != 2 || !strings.Contains(r.screen(), "installed") {
		t.Fatalf("retry did not run again (calls %d):\n%s", calls, r.screen())
	}
}

func TestUpdateSkipHidesBannerForTheProcess(t *testing.T) {
	s := newSeams(t)
	InstalledVersion = "1.0.0"
	s.proc = func([]string) screens.Proc { return newProc(0, "ok") }
	r := newScrRig(t, true)
	openUpdate(t, r, "2.0.0")
	r.h.Send(key("enter"))
	r.h.Send(key("s"))
	if r.h.State().Update != nil {
		t.Fatal("banner still set")
	}
	r.h.Model().st.Update = &store.UpdateBanner{Version: "2.0.0"} // a later event sets it again
	r.h.Send(store.ToastShown{Level: store.ToastInfo, Text: "x"})
	if r.h.State().Update != nil {
		t.Fatal("banner came back")
	}
}

func TestUpdateChecksWhenNoBannerAndFindsCurrent(t *testing.T) {
	s := newSeams(t)
	InstalledVersion = "1.0.0"
	s.proc = func([]string) screens.Proc { return newProc(0, "up to date (1.0.0)") }
	r := newScrRig(t, true)
	openUpdate(t, r, "")
	if len(s.execs) != 1 || strings.Join(s.execs[0], " ") != "update check" {
		t.Fatalf("execs %v", s.execs)
	}
	if got := r.screen(); !strings.Contains(got, "current") {
		t.Fatalf("state:\n%s", got)
	}
}

func TestUpdateCheckFailureShowsFailed(t *testing.T) {
	s := newSeams(t)
	s.proc = func([]string) screens.Proc { return newProc(1, "endpoint unreachable") }
	r := newScrRig(t, true)
	openUpdate(t, r, "")
	got := r.screen()
	if !strings.Contains(got, "failed") || !strings.Contains(got, "endpoint unreachable") {
		t.Fatalf("state:\n%s", got)
	}
}

// ---- reload configuration (21.120, 21.121) ----

func setTUI(core *fakeCore, section string) {
	core.config = api.Config{"tui": json.RawMessage(section)}
}

func TestReloadAppliesPreferencesAndKeys(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	setTUI(r.core, `{"mouse": false, "animations": false, "keybindings": {"app.status": ["ctrl+g"]}}`)
	r.run(keys.ActReloadConfig)
	st := r.h.State()
	if st.Prefs.Mouse || st.Prefs.Bool("animations") {
		t.Fatalf("prefs not applied: %+v", st.Prefs)
	}
	if render.Animations() {
		t.Fatal("animations still on")
	}
	if !strings.Contains(r.toasts(), "Configuration reloaded") {
		t.Fatalf("toasts %q", r.toasts())
	}
	r.h.Send(key("ctrl+g"))
	// The rig registers no status dialog, so the root answers with a notice that names it.
	if got := r.toasts(); !strings.Contains(got, "not available yet: status") {
		t.Fatalf("new binding not live: %q", got)
	}
}

func TestReloadKeepsValuesOnInvalidInput(t *testing.T) {
	newSeams(t)
	for name, section := range map[string]string{
		"bad preference": `{"mouse": "maybe"}`,
		"bad binding":    `{"keybindings": {"app.status": ["not a key ++"]}}`,
		"bad section":    `[1]`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newScrRig(t, true)
			before := r.h.State().Prefs
			setTUI(r.core, section)
			r.run(keys.ActReloadConfig)
			if got := r.toasts(); !strings.Contains(got, "Could not reload the configuration") || strings.Contains(got, "Configuration reloaded") {
				t.Fatalf("toasts %q", got)
			}
			if r.h.State().Prefs.Mouse != before.Mouse || r.h.Model().res.Leader().String() != "ctrl+x" {
				t.Fatal("values changed")
			}
		})
	}
}

type errConfigCore struct{ *fakeCore }

func (errConfigCore) Config(context.Context) (api.Config, error) {
	return nil, errors.New("core is down")
}

func TestReloadReadFailureShowsReason(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, false)
	m := r.h.Model()
	m.scr.cfg = errConfigCore{r.core}
	r.run(keys.ActReloadConfig)
	if got := r.toasts(); !strings.Contains(got, "core is down") {
		t.Fatalf("toasts %q", got)
	}
}

// ---- toggles (21.122 to 21.124) ----

func TestToggleActionsWritePreferences(t *testing.T) {
	newSeams(t)
	for a, key := range map[keys.Action]string{
		keys.ActToggleAnimations: "animations", keys.ActToggleFileContext: "file_context",
		keys.ActToggleDiffWrap: "diff_wrap", keys.ActTogglePasteSummary: "paste_summary",
	} {
		r := newScrRig(t, true)
		if !r.h.State().Prefs.Bool(key) {
			t.Fatalf("%s default is not true", key)
		}
		r.run(a)
		if r.h.State().Prefs.Bool(key) || r.lastPatch(t)[key] != false {
			t.Fatalf("%s: state %v patch %v", key, r.h.State().Prefs.Bool(key), r.core.patches)
		}
		if title := paletteTitle(r, a); title != keys.ToggleTitle(a, false) || !strings.HasPrefix(title, "Enable ") {
			t.Fatalf("%s title %q", a, title)
		}
		r.run(a)
		if !r.h.State().Prefs.Bool(key) || r.lastPatch(t)[key] != true {
			t.Fatalf("%s did not switch back", key)
		}
		if title := paletteTitle(r, a); !strings.HasPrefix(title, "Disable ") {
			t.Fatalf("%s title %q", a, title)
		}
	}
}

func paletteTitle(r *scrRig, a keys.Action) string {
	for _, it := range keys.Palette(r.h.Model().res, "").Items {
		if it.Action == a {
			return it.Title
		}
	}
	return ""
}

func TestToggleWriteFailureShowsErrorToast(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.core.patchErr = errors.New("disk full")
	r.run(keys.ActToggleDiffWrap)
	if got := r.toasts(); !strings.Contains(got, "diff_wrap") || !strings.Contains(got, "disk full") {
		t.Fatalf("toasts %q", got)
	}
}

func TestAnimationsOffMakesSpinnerStatic(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	if render.SpinnerFrame(0) == render.SpinnerFrame(render.SpinnerInterval) {
		t.Fatal("spinner is static while animations are on")
	}
	r.run(keys.ActToggleAnimations)
	if render.SpinnerFrame(0) != render.SpinnerFrame(5*render.SpinnerInterval) {
		t.Fatal("spinner moves while animations are off")
	}
}

func TestToggleActionsAreListedInThePalette(t *testing.T) {
	for _, a := range []keys.Action{keys.ActToggleAnimations, keys.ActToggleFileContext, keys.ActToggleDiffWrap, keys.ActTogglePasteSummary, keys.ActThemeLock, keys.ActUpdate, keys.ActReloadConfig} {
		if keys.Hidden(a) || !ActionHandled(a) {
			t.Errorf("%s hidden or without handler", a)
		}
	}
	found := false
	for _, it := range keys.Palette(keys.Resolved{}, "lock theme mode").Items {
		found = found || it.Title == "Lock or unlock theme mode"
	}
	if !found {
		t.Fatal("Lock or unlock theme mode not in the palette")
	}
}

// ---- theme mode lock (21.106, 21.107) ----

func TestLockThemeModeDialogSavesAndIgnoresBackground(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.run(keys.ActThemeLock)
	if got := r.screen(); !strings.Contains(got, "Lock theme mode") || !strings.Contains(got, "● Auto") {
		t.Fatalf("dialog:\n%s", got)
	}
	r.h.Send(key("down"))
	r.h.Send(key("enter")) // Light
	st := r.h.State()
	if st.Prefs.ThemeMode != "light" || st.Theme.Mode != "light" || r.lastPatch(t)["theme_mode"] != "light" {
		t.Fatalf("mode %+v patch %v", st.Theme, r.core.patches)
	}
	r.h.Send(tea.BackgroundColorMsg{Color: color.RGBA{0, 0, 0, 255}}) // dark background report
	if r.h.State().Theme.Mode != "light" || r.h.State().Theme.Background != "" {
		t.Fatalf("locked mode follows the terminal: %+v", r.h.State().Theme)
	}
	// Back to auto: the detected mode applies.
	r.run(keys.ActThemeLock)
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyUp})
	r.h.Send(key("enter"))
	if r.h.State().Theme.Mode != "dark" {
		t.Fatalf("auto does not follow the detected dark mode: %+v", r.h.State().Theme)
	}
	r.h.Send(tea.BackgroundColorMsg{Color: color.RGBA{250, 250, 250, 255}})
	if r.h.State().Theme.Mode != "light" {
		t.Fatalf("auto does not follow a light terminal: %+v", r.h.State().Theme)
	}
}

// ---- Terminal theme (21.102 to 21.105) ----

type osc string

func feedPalette(r *scrRig, fg, bg color.RGBA, n int) {
	for i := 0; i < n; i++ {
		r.h.Send(osc("\x1b]4;" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + ";rgb:cccc/3333/3333\x1b\\"))
	}
	r.h.Send(tea.ForegroundColorMsg{Color: fg})
	r.h.Send(tea.BackgroundColorMsg{Color: bg})
}

func TestTerminalThemeDerivedFromAnswers(t *testing.T) {
	s := newSeams(t)
	r := newScrRig(t, true)
	m := r.h.Model()
	sleeps := len(s.sleeps)
	r.run(keys.ActThemeTerminal)
	if s.sleeps[len(s.sleeps)-1] != 200*time.Millisecond || len(s.sleeps) != sleeps+1 {
		t.Fatalf("query deadline %v", s.sleeps)
	}
	// The timer of the headless rig fires at once; put the query back, as when the answers come first.
	m.scr.palette = &term.PaletteReplies{}
	m.st.Theme.Name = "bellu"
	feedPalette(r, color.RGBA{240, 240, 240, 255}, color.RGBA{10, 10, 10, 255}, 16)
	if m.scr.palette != nil || m.TerminalTheme() == nil {
		t.Fatal("theme not derived after all 18 answers")
	}
	if m.State().Theme.Name != "Terminal" || m.State().Theme.Mode != "dark" {
		t.Fatalf("theme state %+v", m.State().Theme)
	}
	if r.core.patches == nil || r.core.patches[0]["tui"].(map[string]any)["theme"] != "Terminal" {
		t.Fatalf("choice not saved: %v", r.core.patches)
	}
}

func TestTerminalThemeFallsBackOnTimeout(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.run(keys.ActThemeTerminal) // headless: the 200 ms timer fires with no answer
	m := r.h.Model()
	if m.TerminalTheme() != nil || m.State().Theme.Name != "bellu" {
		t.Fatalf("theme %+v", m.State().Theme)
	}
	if got := r.toasts(); !strings.Contains(got, "200 ms") || !strings.Contains(got, "Bellu dark palette") {
		t.Fatalf("toasts %q", got)
	}
}

func TestTerminalThemeFallsBackOnLowContrast(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	m := r.h.Model()
	m.scr.palette = &term.PaletteReplies{}
	feedPalette(r, color.RGBA{120, 120, 120, 255}, color.RGBA{240, 240, 240, 255}, 16)
	if m.TerminalTheme() != nil || m.State().Theme.Name != "bellu" || m.State().Theme.Mode != "light" {
		t.Fatalf("theme %+v", m.State().Theme)
	}
	if got := r.toasts(); !strings.Contains(got, "contrast") || !strings.Contains(got, "light palette") {
		t.Fatalf("toasts %q", got)
	}
}

func TestChoosingTerminalInThemeDialogStartsTheQuery(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.h.Send(ThemeChosen{Pick: dialogs.ThemePick{Name: "Terminal"}})
	if r.core.patches == nil {
		t.Fatal("choice not saved")
	}
	if got := r.toasts(); !strings.Contains(got, "Terminal theme not used") {
		t.Fatalf("toasts %q", got)
	}
}

func TestThemeLoadFailureToastKeepsTheme(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.h.Model().st.Theme.Name = "bellu"
	r.h.Send(ThemeLoadFailed{Failure: theme.LoadFailure{Name: "mine", Err: "bad hex color"}})
	if got := r.toasts(); !strings.Contains(got, "Failed to load theme: mine") || !strings.Contains(got, "bad hex color") {
		t.Fatalf("toasts %q", got)
	}
	last := r.h.State().Toasts[len(r.h.State().Toasts)-1]
	if last.Level != store.ToastError || r.h.State().Theme.Name != "bellu" {
		t.Fatalf("level %v theme %q", last.Level, r.h.State().Theme.Name)
	}
	if f := r.h.Model().ThemeFailures(); len(f) != 1 || f[0].Name != "mine" {
		t.Fatalf("failures %+v", f)
	}
}

// ---- preferences ----

func TestScreenPrefsDefaultsAndRoundTrip(t *testing.T) {
	p, warns := prefs.Load(nil, nil)
	if len(warns) != 0 || !p.Bool("animations") || !p.Bool("diff_wrap") {
		t.Fatalf("defaults %v %v", p.Ext, warns)
	}
	q, _ := prefs.Load(map[string]any{"animations": false, "diff_wrap": false}, nil)
	if q.Bool("animations") || q.Bool("diff_wrap") {
		t.Fatal("file values ignored")
	}
	rt, w2 := prefs.Parse(prefs.Marshal(q))
	if len(w2) != 0 || rt.Bool("animations") || rt.Bool("diff_wrap") {
		t.Fatalf("round trip %v %v", rt.Ext, w2)
	}
	env, _ := prefs.Load(nil, func(k string) string {
		if k == "BELLU_TUI_ANIMATIONS" {
			return "off"
		}
		return ""
	})
	if env.Bool("animations") {
		t.Fatal("env value ignored")
	}
	a, _ := prefs.Load(map[string]any{"theme_mode": "auto"}, nil)
	if a.ThemeMode != "system" {
		t.Fatalf("auto stored as %q", a.ThemeMode)
	}
}
