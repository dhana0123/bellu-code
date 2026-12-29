package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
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
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

const customThemeJSON = `{"name":"Ember","id":"ember","dark":{"palette":{"primary":"#112233"},"overrides":{"surface-base":"#0a0b0c"}}}`

// themeDirWith writes files into <data dir>/tui/themes and returns the data dir.
func themeDirWith(t *testing.T, files map[string]string) string {
	t.Helper()
	data := t.TempDir()
	dir := tuiThemesDir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func TestTUIThemesDirIsUnderTheDataDirectory(t *testing.T) {
	if got := tuiThemesDir("/d"); got != filepath.Join("/d", "tui", "themes") {
		t.Fatalf("dir = %q", got)
	}
	if tuiThemesDir("") != "" {
		t.Fatal("no data directory must give no themes directory")
	}
}

func TestLoadTUIThemesSplitsLoadedAndFailedFiles(t *testing.T) {
	data := themeDirWith(t, map[string]string{
		"ember.json":    customThemeJSON,
		"broken.json":   `{"name": `,
		"badhex.json":   `{"name":"Bad","dark":{"palette":{"primary":"#12"}}}`,
		"bellu.json":    `{"name":"Bellu","dark":{"palette":{}}}`,
		"notes.txt":     "not a theme",
		"terminal.json": `{"name":"terminal"}`,
	})
	got := loadTUIThemes(tuiThemesDir(data))
	if names := got.Names(); len(names) != 1 || names[0] != "Ember" {
		t.Fatalf("loaded = %v, want [Ember]", names)
	}
	th := got.Lookup("Ember")
	if th == nil {
		t.Fatal("Lookup(Ember) = nil")
	}
	if c, err := th.Color(theme.Dark, "primary"); err != nil || c.Hex() != "#112233" {
		t.Fatalf("custom primary = %v, %v", c, err)
	}
	if c, err := th.Color(theme.Light, "primary"); err != nil || c.Hex() == "#112233" {
		t.Fatalf("omitted light tokens must take the Bellu value: %v, %v", c, err)
	}
	var failed []string
	for _, f := range got.Failures() {
		failed = append(failed, f.Name)
		if !strings.Contains(f.Err, f.Name) && f.Name != "terminal" && f.Name != "bellu" {
			t.Errorf("error for %q does not name the file: %q", f.Name, f.Err)
		}
		if f.Err == "" {
			t.Errorf("failure %q has no message", f.Name)
		}
	}
	if strings.Join(failed, ",") != "badhex,bellu,broken,terminal" {
		t.Fatalf("failed = %v", failed)
	}
	if got.Lookup("Bad") != nil || got.Lookup("nope") != nil {
		t.Fatal("a failed or unknown theme must not resolve")
	}
}

func TestLoadTUIThemesMissingDirectoryIsEmpty(t *testing.T) {
	for _, dir := range []string{"", filepath.Join(t.TempDir(), "absent")} {
		got := loadTUIThemes(dir)
		if len(got.Names()) != 0 || len(got.Failures()) != 0 || len(got.startMessages()) != 0 {
			t.Fatalf("dir %q: %v %v", dir, got.Names(), got.Failures())
		}
	}
	var nilThemes *tuiThemes
	if nilThemes.Names() != nil || nilThemes.Lookup("x") != nil || nilThemes.Failures() != nil {
		t.Fatal("a nil set must be empty")
	}
}

func TestLaunchQueuesAThemeLoadFailedPerBrokenFile(t *testing.T) {
	data := themeDirWith(t, map[string]string{"ember.json": customThemeJSON, "broken.json": "{", "worse.json": `{"name":"W","light":{"palette":{"x":"red"}}}`})
	l := tuiLaunch{DataDir: data}
	l.loadThemes()
	var failed []string
	for _, m := range l.Start {
		if f, ok := m.(app.ThemeLoadFailed); ok {
			failed = append(failed, f.Failure.Name)
		}
	}
	if strings.Join(failed, ",") != "broken,worse" {
		t.Fatalf("start messages = %v", l.Start)
	}
}

// A real start: the toast names the failed theme, the theme dialog lists the
// custom theme and the failed rows, choosing the custom theme repaints with it
// and the choice is saved with the other theme preferences.
func TestStartupLoadsCustomThemesAndReportsFailures(t *testing.T) {
	data := themeDirWith(t, map[string]string{"ember.json": customThemeJSON, "broken.json": "{"})
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	act, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	l := tuiLaunch{Client: client, Files: statefiles.NewMemory(), Theme: act, Prefs: prefs.Default(), DataDir: data}
	l.loadThemes()
	runner := &app.Runner{API: client}
	reg := buildTUIRegistry(l, runner)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: l.Prefs, Start: l.Start, Themes: l.Themes.Lookup}, 100, 30)
	var toast string
	for _, ts := range h.State().Toasts {
		toast += ts.Text + "\n"
	}
	if !strings.Contains(toast, "Failed to load theme: broken") || !strings.Contains(toast, "broken.json") {
		t.Fatalf("toasts = %q", toast)
	}
	if h.State().Theme.Colors != nil {
		t.Fatal("a failed theme must leave the Bellu theme in use")
	}
	h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: app.DialogThemes}})
	screen := viewNoErrors(h)
	for _, want := range []string{"Ember", "custom", "broken"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("theme dialog lacks %q:\n%s", want, screen)
		}
	}
	h.Send(app.ThemeChosen{Pick: dialogs.ThemePick{Name: "Ember"}})
	if h.State().Theme.Colors != l.Themes.Lookup("Ember") || h.State().Theme.Name != "Ember" {
		t.Fatalf("theme state after choosing Ember: %+v", h.State().Theme)
	}
	if h.State().Prefs.Theme != "Ember" {
		t.Fatalf("the choice is not kept in the preferences: %q", h.State().Prefs.Theme)
	}
}

// homeHarness runs the real views of the run on the home route.
func homeHarness(t *testing.T, l tuiLaunch) (*app.Headless, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	l.Client = client
	runner := &app.Runner{API: client, Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in tests") }}
	reg := buildTUIRegistry(l, runner)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Context: ctx, Prefs: l.Prefs, Start: l.Start, Themes: l.Themes.Lookup}, 100, 30)
	h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	return h, cancel
}

const (
	belluStrongSGR    = "38;2;237;237;237m" // Bellu `text-strong`, dark: the hint keys on Home
	terminalStrongSGR = "38;2;240;240;240m" // the foreground of the answers below
	emberPrimarySGR   = "38;2;17;34;51m"    // `primary` of the custom theme
	belluPrimarySGR   = "38;2;255;74;35m"   // #FF4A23
)

// Choosing Terminal repaints the home view with the colors derived from the
// terminal's answers, the primary color stays #FF4A23, and choosing Bellu again
// restores the Bellu colors (Requirements 21.102 to 21.104).
func TestChoosingTerminalThemeRepaintsTheViews(t *testing.T) {
	act, _ := theme.NewActive()
	h, stopTimers := homeHarness(t, tuiLaunch{Files: statefiles.NewMemory(), Theme: act, Prefs: prefs.Default()})
	before := viewNoErrors(h)
	if !strings.Contains(before, belluStrongSGR) || strings.Contains(before, terminalStrongSGR) {
		t.Fatalf("launch frame is not Bellu:\n%q", before)
	}
	if os.Getenv("DUMPV") != "" {
		t.Logf("%q", before)
	}
	// With the context ended the 200 ms palette timer never fires, so the
	// answers decide, as on a terminal that answers quickly.
	stopTimers()
	h.Send(app.RunAction{Action: keys.ActThemeTerminal})
	for i := 0; i < 16; i++ {
		h.Send(fmt.Sprintf("\x1b]4;%02d;rgb:cccc/3333/3333\x1b\\", i))
	}
	h.Send(tea.ForegroundColorMsg{Color: color.RGBA{240, 240, 240, 255}})
	h.Send(tea.BackgroundColorMsg{Color: color.RGBA{10, 10, 10, 255}})
	derived := h.Model().TerminalTheme()
	if derived == nil || h.State().Theme.Colors != derived {
		t.Fatalf("the derived theme is not the one in use: %+v", h.State().Theme)
	}
	after := viewNoErrors(h)
	if !strings.Contains(after, terminalStrongSGR) || strings.Contains(after, belluStrongSGR) {
		t.Fatalf("frame after choosing Terminal keeps the launch colors:\n%q", after)
	}
	if !strings.Contains(after, "38;2;255;74;35m") {
		t.Fatalf("primary must stay #FF4A23:\n%q", after)
	}
	if h.State().Prefs.Theme != "Terminal" {
		t.Fatalf("choice not kept in the preferences: %q", h.State().Prefs.Theme)
	}
	h.Send(app.ThemeChosen{Pick: dialogs.ThemePick{Name: "bellu"}})
	if got := viewNoErrors(h); !strings.Contains(got, belluStrongSGR) || strings.Contains(got, terminalStrongSGR) {
		t.Fatalf("choosing Bellu did not restore the colors:\n%q", got)
	}
}

// A custom theme chosen in the dialog repaints the views with its tokens, and a
// theme saved in the preferences is in use from the first frame.
func TestCustomThemeRepaintsTheViews(t *testing.T) {
	data := themeDirWith(t, map[string]string{"ember.json": customThemeJSON})
	act, _ := theme.NewActive()
	l := tuiLaunch{Files: statefiles.NewMemory(), Theme: act, Prefs: prefs.Default(), DataDir: data}
	l.loadThemes()
	h, _ := homeHarness(t, l)
	if got := viewNoErrors(h); strings.Contains(got, emberPrimarySGR) {
		t.Fatalf("custom colors before the choice:\n%q", got)
	}
	h.Send(app.ThemeChosen{Pick: dialogs.ThemePick{Name: "Ember"}})
	if got := viewNoErrors(h); !strings.Contains(got, emberPrimarySGR) || strings.Contains(got, belluPrimarySGR) {
		t.Fatalf("frame after choosing Ember:\n%q", got)
	}
	l.Prefs.Theme = "Ember"
	h2, _ := homeHarness(t, l)
	if got := viewNoErrors(h2); !strings.Contains(got, emberPrimarySGR) {
		t.Fatalf("saved custom theme not in use at start:\n%q", got)
	}
	l.Prefs.Theme = "Gone"
	h3, _ := homeHarness(t, l)
	if got := viewNoErrors(h3); !strings.Contains(got, belluPrimarySGR) {
		t.Fatalf("an unknown saved theme must fall back to Bellu:\n%q", got)
	}
}

// viewNoErrors closes the error card (the Core of these tests is unreachable,
// so saving a theme fails) and returns the frame.
func viewNoErrors(h *app.Headless) string {
	for _, ts := range h.State().Toasts {
		if ts.Level == store.ToastError {
			h.Send(store.ToastExpired{ID: ts.ID})
		}
	}
	return h.View()
}
