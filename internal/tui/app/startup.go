package app

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// InstalledVersion is the version of this executable, for the Update dialog
// and the crash report. The `bellu` command sets it at start; when it is empty
// the Update dialog learns it from `bellu update check`.
var InstalledVersion string

// Test seams of the screens. They are package variables so a test replaces
// them without a terminal, a child process or a real clock.
var (
	screensTTY = func() bool { return term.IsTerminal(os.Stdout) && term.IsTerminal(os.Stdin) }
	// screensExec starts the TUI executable as a child process.
	screensExec screens.Exec = screens.ExecSelf
	// screensSleep waits for d or until ctx ends.
	screensSleep = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
	// screensCopy puts text on the clipboard.
	screensCopy = term.Copy
	// screensSpin keeps a timer running that advances the splash spinner. A test
	// that runs timers at once turns it off, or the timer would never end.
	screensSpin = true
	// screensAutoUpdate starts the background update check. A test that runs
	// timers at once turns it off, or the check would repeat without end.
	screensAutoUpdate = true
)

// Timer tags.
const (
	tagSplash      = "splash"
	tagSplashHide  = "splash-hide"
	tagSpin        = "spin"
	tagPalette     = "palette"
	tagRetryCheck  = "retry-check"
	spinInterval   = render.SpinnerInterval
	retryCheckWait = 2 * time.Second
)

// configReader reads the Core configuration (GET /api/config).
type configReader interface {
	Config(ctx context.Context) (api.Config, error)
}

// infoReader reads the Core version (GET /api/info).
type infoReader interface {
	Info(ctx context.Context) (wire.Info, error)
}

// screenTimer is the result of a timer effect.
type screenTimer struct{ Tag string }

// screensState is everything the screens of task 22.9 keep on the Model. The
// fields the effect goroutines touch (proc) are guarded by mu.
type screensState struct {
	opts    Options
	reg     *Registry
	enabled bool // draw the splash and query the terminal: a real terminal only
	animate bool // keep a timer that advances the spinner
	started time.Time

	splash screens.Splash
	crash  *screens.Crash

	failures      []screens.Failure
	coreVersion   string
	themeFailures []theme.LoadFailure
	terminalTheme *theme.Theme
	palette       *term.PaletteReplies
	detected      theme.Mode
	raw           []string
	fx            []store.Effect

	cfg  configReader
	info infoReader

	mu   sync.Mutex
	proc screens.Proc
}

// screensByReg finds the state of the model that uses a registry, for the
// dialog factories, which receive no model.
var screensByReg sync.Map // *Registry -> *screensState

// initScreens sets up the screens at the end of New.
func (m *Model) initScreens(opts Options) {
	sc := &screensState{opts: opts, reg: m.reg, started: m.now(), detected: theme.Dark}
	sc.enabled = screensTTY()
	sc.animate = sc.enabled && screensSpin
	if r, ok := opts.Runner.(*Runner); ok && r != nil {
		sc.cfg, _ = r.API.(configReader)
		sc.info, _ = r.API.(infoReader)
	}
	m.scr = sc
	screensByReg.Store(m.reg, sc)
	m.registerScreenDialogs()
	m.applyDisplayPrefs()
	if n := m.st.Prefs.Theme; n != "" && !strings.EqualFold(n, theme.TerminalThemeName) && !strings.EqualFold(n, dialogs.BelluThemeName) {
		if opts.Themes != nil && opts.Themes(n) != nil {
			m.st.Theme.Name = n
			m.applyThemeColors(n)
		}
	}
}

// screenStart returns the commands the screens run at start: the splash
// timer, the background query and the palette query of the Terminal theme.
func (m *Model) screenStart() []command {
	sc := m.scr
	if sc == nil || !sc.enabled {
		return nil
	}
	cmds := m.effects(store.NewEffect(screens.EffTimer, "tag", tagSplash, "ms", strconv.Itoa(int(screens.SplashDelay/time.Millisecond))))
	if !theme.Locked(m.st.Prefs.ThemeMode) {
		cmds = append(cmds, command{raw: "\x1b]11;?\x1b\\"})
	}
	if strings.EqualFold(m.st.Prefs.Theme, theme.TerminalThemeName) {
		cmds = append(cmds, m.beginPalette()...)
	}
	if screensAutoUpdate && !autoUpdateDisabled(m.getenv) {
		cmds = append(cmds, m.effects(timerEffect(tagUpdateCheck, updateFirstCheck))...)
	}
	return cmds
}

// queueRaw asks for text to be written to the terminal after the current
// message.
func (sc *screensState) queueRaw(s string) { sc.raw = append(sc.raw, s) }

// later queues effects that a message handler could not return because it did
// not consume the message. apply runs them after the message.
func (sc *screensState) later(fx ...store.Effect) { sc.fx = append(sc.fx, fx...) }

// flushRaw returns the queued terminal writes as commands.
func (sc *screensState) flushRaw() []command {
	if sc == nil || len(sc.raw) == 0 {
		return nil
	}
	out := make([]command, 0, len(sc.raw))
	for _, s := range sc.raw {
		out = append(out, command{raw: s})
	}
	sc.raw = nil
	return out
}

// timerEffect returns the effect that sends screenTimer{tag} after d.
func timerEffect(tag string, d time.Duration) store.Effect {
	return store.NewEffect(screens.EffTimer, "tag", tag, "ms", strconv.Itoa(int(d/time.Millisecond)))
}

// ---- the Startup_Splash (Requirements 21.108 to 21.110) ----

// splashTimer handles the timers of the splash.
func (m *Model) splashTimer(tag string) []store.Effect {
	sc := m.scr
	switch tag {
	case tagSplash:
		sc.splash.OnDelay(m.now())
		if sc.splash.Visible() && sc.animate && render.Animations() {
			return []store.Effect{timerEffect(tagSpin, spinInterval)}
		}
	case tagSpin:
		if sc.splash.Visible() && sc.animate && render.Animations() {
			return []store.Effect{timerEffect(tagSpin, spinInterval)}
		}
	case tagSplashHide:
		sc.splash.Expire(m.now())
	case tagUpdateCheck:
		return []store.Effect{store.NewEffect(effUpdateBG)}
	case tagRetryCheck:
		if !sc.splash.DataSeen() {
			sc.splash.SetError("The Core cannot be reached.")
		}
	}
	return nil
}

// firstData tells the splash that Core data arrived. It returns the effect
// that hides the splash once its hold time is over.
func (m *Model) firstData() []store.Effect {
	sc := m.scr
	if sc.splash.DataSeen() {
		return nil
	}
	sc.splash.SetError("")
	if d := sc.splash.OnData(m.now()); d > 0 {
		return []store.Effect{timerEffect(tagSplashHide, d+time.Millisecond)}
	}
	return nil
}

// splashKey handles the Retry and Quit keys of the splash error. It reports
// whether the key was used.
func (m *Model) splashKey(key string) ([]store.Effect, bool) {
	sc := m.scr
	if !sc.splash.Visible() || sc.splash.Error() == "" {
		return nil, false
	}
	switch key {
	case "r":
		sc.splash.SetError("")
		return []store.Effect{store.NewEffect(store.EffLoadSessions), timerEffect(tagRetryCheck, retryCheckWait)}, true
	case "q", "esc":
		return []store.Effect{store.NewEffect(store.EffQuit)}, true
	}
	return nil, false
}

// ---- drawing ----

func (m *Model) painter() screens.Painter {
	return screens.PainterWith(m.st.Theme.Mode, m.st.Theme.Colors)
}

// screenFrame returns the frame of a screen that fills the terminal: the
// Error_Screen or the Startup_Splash.
func (m *Model) screenFrame() (string, bool) {
	sc := m.scr
	if sc == nil {
		return "", false
	}
	w, h := m.st.Size.Width, m.st.Size.Height
	switch {
	case sc.crash != nil:
		sc.crash.Dark = m.st.Theme.Mode != "light"
		return strings.Join(sc.crash.Render(w, h), "\n"), true
	case sc.splash.Visible():
		glyph := screens.SpinnerGlyph(m.now().Sub(sc.started), sc.animate && render.Animations())
		return strings.Join(screens.SplashLines(w, h, m.painter(), &sc.splash, glyph), "\n"), true
	}
	return "", false
}

// ---- display preferences ----

// toggleKeys maps each toggle action to the `tui` key it switches.
var toggleKeys = map[keys.Action]string{
	keys.ActToggleAnimations:   "animations",
	keys.ActToggleFileContext:  "file_context",
	keys.ActToggleDiffWrap:     "diff_wrap",
	keys.ActTogglePasteSummary: "paste_summary",
}

// applyDisplayPrefs pushes the values of the display preferences to the
// places that read them: the spinner and the palette titles of the toggles.
func (m *Model) applyDisplayPrefs() {
	p := m.st.Prefs
	render.SetAnimations(p.Bool("animations"))
	for a, k := range toggleKeys {
		keys.SetToggleState(a, p.Bool(k))
	}
}

// crashEnv returns the lines of the crash report header.
func crashEnv(getenv func(string) string) (osName, termName string) {
	termName = getenv("TERM_PROGRAM")
	if t := getenv("TERM"); t != "" {
		if termName != "" {
			termName += " "
		}
		termName += "(" + t + ")"
	}
	return runtime.GOOS + "/" + runtime.GOARCH, termName
}

// afterApply adds the commands that the screens queued while a message was
// handled: effects of observers and terminal writes.
func (m *Model) afterApply(cmds []command) []command {
	sc := m.scr
	if sc == nil {
		return cmds
	}
	if len(sc.fx) > 0 {
		fx := sc.fx
		sc.fx = nil
		cmds = append(cmds, m.effects(fx...)...)
	}
	return append(cmds, sc.flushRaw()...)
}
