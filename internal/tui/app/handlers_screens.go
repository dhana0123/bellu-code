package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// The actions of task 22.9 are run by handlers registered here, so they need
// no entry in ViewActions.
func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActThemeLock:     func(*Model, Env, keys.Action) Outcome { return openKind(screens.KindThemeLock) },
		keys.ActThemeTerminal: func(m *Model, _ Env, _ keys.Action) Outcome { return m.selectTerminalTheme() },
		keys.ActUpdate:        func(*Model, Env, keys.Action) Outcome { return openKind(screens.KindUpdate) },
		keys.ActDiagnostics:   func(*Model, Env, keys.Action) Outcome { return openKind(screens.KindDiagnostics) },
		keys.ActReloadConfig: func(*Model, Env, keys.Action) Outcome {
			return Outcome{Effects: []store.Effect{store.NewEffect(screens.EffReload)}}
		},
		keys.ActToggleAnimations:   toggleAction,
		keys.ActToggleFileContext:  toggleAction,
		keys.ActToggleDiffWrap:     toggleAction,
		keys.ActTogglePasteSummary: toggleAction,
	})
	RegisterMsgHandler("screens", -100, screensMessage)
	// Skip hides the update banner for the rest of the process, also when a
	// later event sets it again (Requirement 21.119).
	store.RegisterReducer("screens-update-skip", func(s store.State, _ store.Msg) (store.State, []store.Effect) {
		if updateSkipped.Load() && s.Update != nil {
			s.Update = nil
		}
		return s, nil
	})
}

func openKind(k store.DialogKind) Outcome {
	return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: k}}}}
}

// ---- messages ----

type (
	// copyDone is the answer to screens.EffCopy.
	copyDone struct {
		Label string
		Err   string
	}
	coreInfo       struct{ Version string }
	themeLockPick  struct{ Pick screens.ThemeLockPick }
	diagRetry      struct{}
	updateSkipPick struct{}
)

// ThemeLoadFailed reports a custom theme that failed to load. The TUI shows
// the error toast `Failed to load theme: <name>`, keeps the theme in use and
// remembers the failure for the theme list (Requirement 21.105).
type ThemeLoadFailed struct{ Failure theme.LoadFailure }

// LoadFailed reports a failed Core request of a panel, page or Route_Screen,
// which the Diagnostics_Screen lists (Requirement 21.114).
type LoadFailed struct{ Failure screens.Failure }

// ThemeFailures returns the custom themes that failed to load.
func (m *Model) ThemeFailures() []theme.LoadFailure {
	if m.scr == nil {
		return nil
	}
	return append([]theme.LoadFailure(nil), m.scr.themeFailures...)
}

// TerminalTheme returns the theme derived from the terminal colors, nil until
// the user selected it and the terminal answered.
func (m *Model) TerminalTheme() *theme.Theme {
	if m.scr == nil {
		return nil
	}
	return m.scr.terminalTheme
}

// maxFailures bounds the failures the Diagnostics_Screen keeps.
const maxFailures = 20

func (m *Model) recordFailure(f screens.Failure) []store.Effect {
	sc := m.scr
	if f.At.IsZero() {
		f.At = m.now()
	}
	if f.CoreVersion == "" {
		f.CoreVersion = sc.coreVersion
	}
	sc.failures = append(sc.failures, f)
	if len(sc.failures) > maxFailures {
		sc.failures = sc.failures[len(sc.failures)-maxFailures:]
	}
	if sc.coreVersion == "" && sc.info != nil {
		return []store.Effect{store.NewEffect(screens.EffCopy + "_info")}
	}
	return nil
}

var updateSkipped atomic.Bool

// effInfo is the effect that reads the Core version for the diagnostics.
const effInfo = screens.EffCopy + "_info"

// screensMessage handles the messages of the screens before the root's own
// switch. Messages it only observes return handled=false.
func screensMessage(m *Model, _ Env, msg any) (Outcome, bool) {
	sc := m.scr
	if sc == nil {
		return Outcome{}, false
	}
	switch v := msg.(type) {
	case screenTimer:
		if v.Tag == tagPalette {
			var q queue
			m.finishPalette(&q)
			return Outcome{Msgs: q.msgs}, true
		}
		return Outcome{Effects: m.splashTimer(v.Tag)}, true
	case bgUpdateResult:
		return Outcome{Effects: m.updateResult(v)}, true
	case store.SessionsLoaded:
		sc.later(m.firstData()...)
		return Outcome{}, false
	case api.StreamConnMsg:
		if v.State == api.StreamConnected {
			sc.splash.SetConnected()
		} else if !sc.splash.DataSeen() {
			sc.splash.SetError("The Core cannot be reached.")
		}
		return Outcome{}, false
	case tea.KeyPressMsg:
		if fx, ok := m.splashKey(tea.Key(v).Keystroke()); ok {
			return Outcome{Effects: fx}, true
		}
		return Outcome{}, false
	case tea.BackgroundColorMsg:
		m.backgroundReported(term.FromColor(v.Color))
		return m.paletteProgress(), true
	case tea.ForegroundColorMsg:
		if sc.palette != nil {
			sc.palette.SetColor(true, term.FromColor(v.Color))
			return m.paletteProgress(), true
		}
		return Outcome{}, true
	case ThemeChosen:
		if strings.EqualFold(v.Pick.Name, theme.TerminalThemeName) && v.Pick.Setting == "" {
			return m.selectTerminalTheme(), true
		}
		return Outcome{}, false
	case ThemeLoadFailed:
		sc.themeFailures = append(sc.themeFailures, v.Failure)
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText(v.Failure.Text()), At: m.nowMS()}}}, true
	case LoadFailed:
		return Outcome{Effects: m.recordFailure(v.Failure)}, true
	case PageFailed:
		f := screens.Failure{Method: "GET", Path: "(" + v.Page + " " + v.Section + ")", Message: v.Err}
		if v.Unavailable {
			f.Status = 404
		}
		applyRequestLine(&f, v.Request)
		sc.later(m.recordFailure(f)...)
		return Outcome{}, false
	case panels.Failed:
		f := screens.Failure{Method: "GET", Path: "(panel " + string(v.Panel) + ")", Message: dialogs.Redact(v.Err)}
		applyRequestLine(&f, v.Request)
		sc.later(m.recordFailure(f)...)
		return Outcome{}, false
	case coreInfo:
		sc.coreVersion = v.Version
		for i := range sc.failures {
			if sc.failures[i].CoreVersion == "" {
				sc.failures[i].CoreVersion = v.Version
			}
		}
		return Outcome{}, true
	case copyDone:
		if v.Err != "" {
			return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Copy failed: " + v.Err), At: m.nowMS()}}}, true
		}
		return Outcome{Msgs: []any{store.ToastShown{Level: store.ToastSuccess, Text: v.Label, At: m.nowMS()}}}, true
	case ReloadResult:
		var q queue
		m.reloaded(&q, v)
		return Outcome{Msgs: q.msgs}, true
	case themeLockPick:
		return m.lockTheme(v.Pick), true
	case diagRetry:
		return m.retryFailures(), true
	case screens.UpdateChecked:
		// A check that finds a newer version shows the home update notice.
		if v.Err == "" && v.Available && m.st.Update == nil && !updateSkipped.Load() {
			m.st.Update = &store.UpdateBanner{Version: v.Latest}
		}
		return Outcome{}, false
	case screens.UpdateExited:
		if v.Code == 0 && v.Err == "" && m.st.Update != nil {
			u := *m.st.Update
			u.Installed = true
			m.st.Update = &u
		}
		return Outcome{}, false
	case updateSkipPick:
		if m.st.Update != nil {
			rememberSkipped(m.st.Update.Version)
		}
		updateSkipped.Store(true)
		m.st.Update = nil
		return Outcome{}, true
	}
	if sc.palette != nil {
		// OSC 4 answers arrive as an unknown OSC event (a string type).
		if rv := reflect.ValueOf(msg); rv.IsValid() && rv.Kind() == reflect.String {
			if sc.palette.Add(rv.String()) {
				return m.paletteProgress(), true
			}
		}
	}
	return Outcome{}, false
}

// ---- terminal theme (Requirements 21.102 to 21.104) ----

// selectTerminalTheme starts the palette query for the Terminal theme and
// saves the choice.
func (m *Model) selectTerminalTheme() Outcome {
	m.st.Prefs.Theme = theme.TerminalThemeName
	b, _ := json.Marshal(theme.TerminalThemeName)
	out := Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "theme", "value", string(b))}}
	m.scr.palette = &term.PaletteReplies{}
	m.scr.queueRaw(term.PaletteQuerySeq())
	out.Effects = append(out.Effects, timerEffect(tagPalette, term.PaletteTimeout))
	return out
}

// applyThemeColors sets the theme the views paint with for a theme name: the
// derived Terminal theme once the terminal answered, a custom theme the
// options know, and the Bellu theme (nil) for anything else.
func (m *Model) applyThemeColors(name string) {
	var th *theme.Theme
	switch {
	case name == "" || strings.EqualFold(name, dialogs.BelluThemeName):
	case strings.EqualFold(name, theme.TerminalThemeName):
		if m.scr != nil {
			th = m.scr.terminalTheme
		}
	case m.scr != nil && m.scr.opts.Themes != nil:
		th = m.scr.opts.Themes(name)
	}
	m.st.Theme.Colors = th
}

// beginPalette starts the query at program start (theme Terminal in the
// preferences).
func (m *Model) beginPalette() []command {
	m.scr.palette = &term.PaletteReplies{}
	return append([]command{{raw: term.PaletteQuerySeq()}}, m.effects(timerEffect(tagPalette, term.PaletteTimeout))...)
}

// paletteProgress finishes the query as soon as all answers are in.
func (m *Model) paletteProgress() Outcome {
	if m.scr.palette == nil || !m.scr.palette.Complete() {
		return Outcome{}
	}
	var q queue
	m.finishPalette(&q)
	return Outcome{Msgs: q.msgs}
}

// finishPalette derives the theme from the answers, or falls back to the
// Bellu palette that matches the terminal background and says why.
func (m *Model) finishPalette(q *queue) {
	sc := m.scr
	r := sc.palette
	if r == nil {
		return
	}
	sc.palette = nil
	pal, fg, bg, ok := r.Result()
	if !ok {
		bgc, has := r.Background()
		m.paletteFallback(q, bgc, has, "the terminal did not answer the color query within 200 ms")
		return
	}
	th, err := theme.DeriveTerminal(pal, fg, bg)
	if err != nil {
		reason := "its text contrast is below 4.5"
		if !errors.Is(err, theme.ErrLowContrast) {
			reason = err.Error()
		}
		m.paletteFallback(q, bg, true, reason)
		return
	}
	sc.terminalTheme = th
	m.st.Theme.Colors = th
	sc.detected = theme.BackgroundMode(bg)
	m.st.Theme.Name = theme.TerminalThemeName
	m.st.Theme.Background = bg.Hex()
	m.st.Theme.Mode = string(theme.ResolveModePref(m.st.Prefs.ThemeMode, sc.detected))
}

func (m *Model) paletteFallback(q *queue, bg theme.RGB, known bool, reason string) {
	mode := m.scr.detected
	if known {
		mode = theme.BackgroundMode(bg)
	}
	mode = theme.ResolveModePref(m.st.Prefs.ThemeMode, mode)
	m.st.Theme.Name = dialogs.BelluThemeName
	m.st.Theme.Colors = nil
	m.st.Theme.Mode = string(mode)
	m.toast(q, store.ToastInfo, fmt.Sprintf("Terminal theme not used: %s. Using the Bellu %s palette.", reason, mode))
}

// backgroundReported applies the terminal background report, unless the mode
// is locked to light or dark (Requirement 21.106).
func (m *Model) backgroundReported(c theme.RGB) {
	sc := m.scr
	sc.detected = theme.BackgroundMode(c)
	if sc.palette != nil {
		sc.palette.SetColor(false, c)
	}
	if theme.Locked(m.st.Prefs.ThemeMode) {
		return
	}
	m.st.Theme.Background = c.Hex()
	m.st.Theme.Mode = string(sc.detected)
}

// lockTheme saves the choice of the lock dialog and applies it.
func (m *Model) lockTheme(p screens.ThemeLockPick) Outcome {
	m.st.Prefs.ThemeMode = p.Stored
	m.st.Theme.Mode = string(theme.ResolveModePref(p.Stored, m.scr.detectedMode(m.st.Theme.Background)))
	return Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "theme_mode", "value", p.Stored)}}
}

// ---- toggles (Requirement 21.124) ----

func toggleAction(m *Model, _ Env, a keys.Action) Outcome {
	key := toggleKeys[a]
	on := !m.st.Prefs.Bool(key)
	ext := make(map[string]any, len(m.st.Prefs.Ext)+1)
	for k, v := range m.st.Prefs.Ext {
		ext[k] = v
	}
	ext[key] = on
	m.st.Prefs.Ext = ext
	m.applyDisplayPrefs()
	return Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", key, "value", strconv.FormatBool(on))}}
}

// ---- diagnostics ----

// retryFailures repeats the loads that failed, or the session list when the
// failures carry no retry.
func (m *Model) retryFailures() Outcome {
	sc := m.scr
	var fx []store.Effect
	for _, f := range sc.failures {
		if f.Retry != nil {
			fx = append(fx, *f.Retry)
		}
	}
	if len(fx) == 0 {
		fx = append(fx, store.NewEffect(store.EffLoadSessions))
	}
	sc.failures = nil
	return Outcome{Effects: fx}
}

// ---- dialogs ----

func (m *Model) registerScreenDialogs() {
	reg := m.reg
	reg.Dialog(screens.KindThemeLock, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{
			Dialog: screens.NewThemeLock(env.State.Prefs.ThemeMode, screens.PainterWith(env.State.Theme.Mode, env.State.Theme.Colors)),
			Done: func(_ Env, r dialogs.Result) Outcome {
				if p, ok := r.Value.(screens.ThemeLockPick); ok && r.Accepted {
					return Outcome{Msgs: []any{themeLockPick{p}}}
				}
				return Outcome{}
			},
		}
	})
	reg.Dialog(screens.KindDiagnostics, func(env Env, _ store.DialogState) *DialogEntry {
		var list []screens.Failure
		if sc := screensFor(reg); sc != nil {
			list = sc.failures
		}
		return &DialogEntry{
			Dialog: screens.NewDiagnostics(list, screens.PainterWith(env.State.Theme.Mode, env.State.Theme.Colors)),
			Done: func(_ Env, r dialogs.Result) Outcome {
				if _, ok := r.Value.(screens.DiagnosticsRetry); ok && r.Accepted {
					return Outcome{Msgs: []any{diagRetry{}}}
				}
				return Outcome{}
			},
		}
	})
	reg.Dialog(screens.KindUpdate, func(env Env, _ store.DialogState) *DialogEntry {
		latest := ""
		if env.State.Update != nil {
			latest = strings.TrimPrefix(env.State.Update.Version, "v")
		}
		installed := strings.TrimPrefix(InstalledVersion, "v")
		animate := env.State.Prefs.Bool("animations")
		return &DialogEntry{
			Dialog: screens.NewUpdate(installed, latest, screens.PainterWith(env.State.Theme.Mode, env.State.Theme.Colors), animate, func() time.Time { return env.Now }),
			Done: func(_ Env, r dialogs.Result) Outcome {
				if !r.Accepted {
					return Outcome{}
				}
				switch r.Value.(type) {
				case screens.UpdateRestart:
					return Outcome{Msgs: []any{RunAction{Action: keys.ActExit}}}
				case screens.UpdateSkip:
					return Outcome{Msgs: []any{updateSkipPick{}}}
				}
				return Outcome{}
			},
		}
	})
}

func screensFor(reg *Registry) *screensState {
	if v, ok := screensByReg.Load(reg); ok {
		return v.(*screensState)
	}
	return nil
}

// ---- effects ----

// screenEffect returns the function that runs an effect of the screens. The
// root runs it off the update loop, like the effects of the runner.
func (m *Model) screenEffect(e store.Effect) (func() []any, bool) {
	sc := m.scr
	if sc == nil {
		return nil, false
	}
	ctx := m.ctx
	switch e.Kind {
	case screens.EffTimer:
		d := time.Duration(atoi(e.Args["ms"], 0)) * time.Millisecond
		tag := e.Args["tag"]
		return func() []any {
			if err := screensSleep(ctx, d); err != nil {
				return nil
			}
			return []any{screenTimer{Tag: tag}}
		}, true
	case screens.EffCopy:
		env := term.ClipboardEnv{Getenv: m.getenv, GOOS: m.goos}
		text, label := e.Args["text"], e.Args["label"]
		return func() []any {
			if _, err := screensCopy(env, text); err != nil {
				return []any{copyDone{Label: label, Err: err.Error()}}
			}
			return []any{copyDone{Label: label}}
		}, true
	case effInfo:
		return func() []any {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if info, err := sc.info.Info(cctx); err == nil {
				return []any{coreInfo{Version: info.Version}}
			}
			return nil
		}, true
	case screens.EffReload:
		return func() []any { return sc.loadConfig(ctx) }, true
	case effUpdateBG:
		return func() []any { return sc.updateBackground(ctx) }, true
	case screens.EffUpdateCheck:
		return func() []any { return sc.updateCheck(ctx) }, true
	case screens.EffUpdateStart:
		return func() []any { return sc.updateStart(ctx) }, true
	case screens.EffUpdateNext:
		return func() []any { return sc.updateNext() }, true
	}
	return nil, false
}

// updateCheck runs `bellu update check` and reads its answer.
func (sc *screensState) updateCheck(ctx context.Context) []any {
	p, err := screensExec(ctx, "update", "check")
	if err != nil {
		return []any{screens.UpdateChecked{Err: err.Error()}}
	}
	var out []string
	for l := range p.Lines() {
		out = append(out, l)
	}
	text := strings.TrimSpace(strings.Join(out, "\n"))
	code, werr := p.Wait()
	if werr != nil || code != 0 {
		if text == "" {
			text = fmt.Sprintf("bellu update check exited with status %d", code)
		}
		return []any{screens.UpdateChecked{Err: dialogs.Redact(text)}}
	}
	installed, latest, avail, ok := screens.ParseCheck(text)
	if !ok {
		if text == "" {
			text = "bellu update check gave no answer"
		}
		return []any{screens.UpdateChecked{Err: dialogs.Redact(text)}}
	}
	return []any{screens.UpdateChecked{Installed: installed, Latest: latest, Available: avail}}
}

// updateStart runs `bellu update install` as a child process and returns its
// first output line or its end.
func (sc *screensState) updateStart(ctx context.Context) []any {
	p, err := screensExec(ctx, "update", "install")
	if err != nil {
		return []any{screens.UpdateStartFailed{Err: err.Error()}}
	}
	sc.mu.Lock()
	sc.proc = p
	sc.mu.Unlock()
	return sc.updateNext()
}

// updateNext returns the next output line of the update, or its exit status.
func (sc *screensState) updateNext() []any {
	sc.mu.Lock()
	p := sc.proc
	sc.mu.Unlock()
	if p == nil {
		return []any{screens.UpdateExited{Code: -1, Err: "the update is not running"}}
	}
	if line, ok := <-p.Lines(); ok {
		return []any{screens.UpdateLine{Line: dialogs.Redact(line)}}
	}
	code, err := p.Wait()
	sc.mu.Lock()
	sc.proc = nil
	sc.mu.Unlock()
	ex := screens.UpdateExited{Code: code}
	switch {
	case err != nil:
		ex.Err = err.Error()
	case code != 0:
		ex.Err = fmt.Sprintf("bellu update exited with status %d", code)
	}
	return []any{ex}
}

// applyRequestLine replaces the placeholder method, path and status of f with
// those of a request line `METHOD path status` (or `METHOD path no answer`) as
// api.RequestLine writes it (Requirement 21.114, 21.137). An empty or
// malformed line leaves f unchanged.
func applyRequestLine(f *screens.Failure, line string) {
	parts := strings.Fields(line)
	if len(parts) < 3 {
		return
	}
	method, path := parts[0], parts[1]
	status := 0
	switch rest := strings.Join(parts[2:], " "); rest {
	case "no answer":
	default:
		n, err := strconv.Atoi(rest)
		if err != nil {
			return
		}
		status = n
	}
	f.Method, f.Path, f.Status = method, path, status
}
