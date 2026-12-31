package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/routes"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// tuiConnectTimeout is the shared deadline of everything before the first
// frame: starting an embedded Core, connecting, and the launch lookups
// (Requirement 1.9).
const tuiConnectTimeout = 10 * time.Second

// tuiUsage is the help text of `bellu tui`.
const tuiUsage = `Usage: bellu tui [flags]

Open the Bellu Code terminal interface.

Flags:
  --url URL        Connect to the Bellu server at URL; never start a server
  --session ID     Open the session with this id
  --continue       Open the latest session of the current project
  --prompt TEXT    Put TEXT in the prompt box without sending it
  --model MODEL    Select a model for new prompts, as provider/model
  --agent NAME     Select an agent for new prompts

--session and --continue cannot be used together.
`

// errSilent marks a failure whose message was already printed.
var errSilent = errors.New("")

// tuiFlags holds the parsed `bellu tui` options.
type tuiFlags struct {
	URL, Session, Prompt, Model, Agent string
	Continue                           bool
	// Dir is the validated positional project directory ("" when absent).
	Dir       string
	PrintLogs bool
}

// Launcher starts an embedded Core. It is implemented with the serve
// machinery in embedded_core.go.
type Launcher interface {
	Start(ctx context.Context) (addr string, stop func(), err error)
}

// tuiLaunch is everything the run phase receives once the Core answered.
type tuiLaunch struct {
	Env      cliEnv
	Base     string
	Password string
	Client   *api.Client
	Start    []any
	Init     func(*store.State)
	Prompt   string
	Prefs    prefs.Prefs
	// Logs holds log records while the alternate screen is active; nil
	// without --print-logs.
	Logs *logHold
	// CoreVersion is the version the Core reported.
	CoreVersion string
	Files       *statefiles.Store
	Theme       *theme.Active
	// Themes holds the custom themes of <data dir>/tui/themes.
	Themes  *tuiThemes
	DataDir string
	Stop    func()
	// Embedded is true when the TUI started the embedded Core itself.
	Embedded bool
}

// tuiRuntime holds the replaceable parts of the command, so tests run it
// without a terminal, a server or a program.
type tuiRuntime struct {
	launcher Launcher
	timeout  time.Duration
	// ttys reports whether stdin and stdout are terminals.
	ttys func() (stdin, stdout bool)
	// run enters the terminal and runs the program; it returns the exit code.
	run func(ctx context.Context, l tuiLaunch) int
}

var tui = tuiRuntime{
	launcher: embeddedCore{},
	timeout:  tuiConnectTimeout,
	ttys:     func() (bool, bool) { return term.IsTerminal(os.Stdin), term.IsTerminal(os.Stdout) },
	run:      runTUIProgram,
}

// parseTUIFlags parses the command line. help is true when -h/--help was given.
func parseTUIFlags(args []string) (f tuiFlags, help bool, err error) {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.URL, "url", "", "")
	fs.StringVar(&f.Session, "session", "", "")
	fs.StringVar(&f.Session, "s", "", "")
	fs.BoolVar(&f.Continue, "continue", false, "")
	fs.BoolVar(&f.Continue, "c", false, "")
	fs.StringVar(&f.Prompt, "prompt", "", "")
	fs.StringVar(&f.Prompt, "p", "", "")
	fs.StringVar(&f.Model, "model", "", "")
	fs.StringVar(&f.Agent, "agent", "", "")
	fs.BoolVar(&f.PrintLogs, "print-logs", false, "")
	// Flags and one positional directory may be mixed in any order.
	var positional []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return f, true, nil
			}
			return f, false, usagef("%v", err)
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(positional) > 1 {
		return f, false, usagef("unexpected argument %q", positional[1])
	}
	set := map[string]bool{}
	fs.Visit(func(x *flag.Flag) {
		switch x.Name {
		case "s":
			set["session"] = true
		case "c":
			set["continue"] = true
		case "p":
			set["prompt"] = true
		default:
			set[x.Name] = true
		}
	})
	// The conflict is reported before anything else is checked or contacted.
	if set["session"] && f.Continue {
		return f, false, usagef("--session and --continue cannot be used together")
	}
	for _, name := range []string{"url", "session", "model", "agent"} {
		var v string
		switch name {
		case "url":
			v = f.URL
		case "session":
			v = f.Session
		case "model":
			v = f.Model
		case "agent":
			v = f.Agent
		}
		if set[name] && strings.TrimSpace(v) == "" {
			return f, false, usagef("--%s needs a value", name)
		}
	}
	if len(positional) == 1 {
		dir, derr := checkProjectDir(positional[0])
		if derr != nil {
			return f, false, derr
		}
		f.Dir = dir
	}
	return f, false, nil
}

// checkProjectDir validates the positional project directory and returns its
// absolute path. The error names the path and the reason (Requirement 20.50).
func checkProjectDir(p string) (string, error) {
	st, err := os.Stat(p)
	switch {
	case err != nil:
		reason := err.Error()
		var pe *os.PathError
		if errors.As(err, &pe) {
			reason = pe.Err.Error()
		}
		return "", usagef("project directory %q: %s", p, reason)
	case !st.IsDir():
		return "", usagef("project directory %q: not a directory", p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", usagef("project directory %q: %v", p, err)
	}
	return abs, nil
}

// logHold writes log records straight to w, or keeps them while held.
type logHold struct {
	mu   sync.Mutex
	w    io.Writer
	held bool
	buf  bytes.Buffer
}

func (h *logHold) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held {
		return h.buf.Write(p)
	}
	return h.w.Write(p)
}

// Hold starts keeping records.
func (h *logHold) Hold() { h.mu.Lock(); h.held = true; h.mu.Unlock() }

// Release writes the kept records and resumes direct writes.
func (h *logHold) Release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = false
	if h.buf.Len() > 0 {
		_, _ = h.w.Write(h.buf.Bytes())
		h.buf.Reset()
	}
}

// versionNewer reports whether dotted version a is greater than b. Versions
// that do not parse (such as "dev") are never newer.
func versionNewer(a, b string) bool {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func versionParts(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return nil, false
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// exitLines returns the lines printed after the terminal is restored
// (Requirements 20.46, 20.47): the resume line when a session is open and
// stdout is a terminal, and a version line when the Core is newer.
func exitLines(sessionID string, stdoutTTY bool, coreVersion, own string) []string {
	if !stdoutTTY {
		return nil
	}
	var out []string
	if versionNewer(coreVersion, own) {
		out = append(out, fmt.Sprintf("Bellu Code %s is available; this is %s", coreVersion, own))
	}
	if sessionID != "" {
		out = append(out, "Resume this session with: bellu tui --session "+sessionID)
	}
	return out
}

// tuiCommand runs `bellu tui`.
func tuiCommand(args []string, env cliEnv) error {
	f, help, err := parseTUIFlags(args)
	if err != nil {
		return err
	}
	if help {
		fmt.Fprint(env.stdout, tuiUsage)
		return nil
	}
	in, out := tui.ttys()
	if term.CheckTTY(in, out, env.stderr) != 0 {
		return errSilent
	}

	if f.Dir != "" {
		if err := os.Chdir(f.Dir); err != nil {
			return usagef("project directory %q: %v", f.Dir, err)
		}
	}
	var logs *logHold
	if f.PrintLogs {
		logs = &logHold{w: env.stderr}
		log.SetOutput(logs)
		slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	}
	// Signals during connect cancel it; the run phase installs the guard's own.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigs, stopSigs := term.NotifyExit()
	defer stopSigs()
	go func() {
		select {
		case <-sigs:
			cancel()
		case <-ctx.Done():
		}
	}()

	conn, err := connectTUI(ctx, f, env)
	if err != nil {
		return err
	}
	conn.Logs = logs
	// From here the terminal guard owns the signals.
	code := tui.run(ctx, conn)
	conn.Stop()
	switch code {
	case exitOK:
		return nil
	case exitUsage:
		return usagef("invalid launch options")
	}
	return errSilent
}

// connectTUI reaches the Core within the shared deadline and collects the
// launch data. It returns with the embedded Core (if any) running; on every
// error path the Core is already stopped.
func connectTUI(root context.Context, f tuiFlags, env cliEnv) (l tuiLaunch, err error) {
	ctx, cancel := context.WithTimeout(root, tui.timeout)
	defer cancel()

	base, password, err := serverProbe(env, f.URL)
	if err != nil {
		return l, err
	}
	stop := func() {}
	embedded := f.URL == "" && base == ""
	if embedded {
		addr, stopCore, serr := tui.launcher.Start(ctx)
		if serr != nil {
			return l, fmt.Errorf("cannot start the embedded server: %w", serr)
		}
		base, stop = "http://"+addr, stopCore
	}
	defer func() {
		if err != nil {
			stop()
		}
	}()
	client, err := api.New(base, auth.Username, password)
	if err != nil {
		return l, err
	}
	info, err := waitForInfo(ctx, client, base)
	if err != nil {
		return l, err
	}

	l = tuiLaunch{CoreVersion: info.Version, Env: env, Base: base, Password: password, Client: client, Stop: stop, Prompt: f.Prompt, Embedded: embedded}
	now := time.Now().UnixMilli()
	toast := func(level store.ToastLevel, text string) {
		l.Start = append(l.Start, store.ToastShown{Level: level, Text: text, At: now})
	}

	// Preferences from the Core config; a failed read keeps the defaults.
	l.Prefs = prefs.Default()
	if cfg, cerr := client.Config(ctx); cerr == nil {
		var section map[string]any
		if raw, ok := cfg["tui"]; ok {
			_ = json.Unmarshal(raw, &section)
		}
		var warns []prefs.Warning
		l.Prefs, warns = prefs.Load(section, os.Getenv)
		for _, w := range warns {
			toast(store.ToastWarning, w.String())
		}
	} else if authFailed(cerr) {
		return l, errAuthFailed
	}
	if dd, derr := config.DataDir(); derr == nil {
		l.DataDir = dd
		l.Files = statefiles.Open(dd, func(msg string) { toast(store.ToastWarning, msg) })
	} else {
		l.Files = statefiles.NewMemory()
	}
	if l.Theme, err = theme.NewActive(); err != nil {
		return l, fmt.Errorf("load the Bellu theme: %w", err)
	}
	// Custom themes: each file that fails shows an error toast and is listed in
	// the theme dialog, and the Bellu theme stays (Requirements 21.105).
	l.loadThemes()

	// --session and --continue choose the first view.
	switch {
	case f.Session != "":
		info, serr := client.Session(ctx, f.Session)
		switch {
		case serr == nil:
			l.Start = append(l.Start,
				store.SessionUpdated{Data: wire.SessionData{Session: info}},
				store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: info.ID}})
		case authFailed(serr):
			return l, errAuthFailed
		case api.IsNotFound(serr):
			return l, fmt.Errorf("session %q was not found", f.Session)
		default:
			return l, fmt.Errorf("cannot read session %q: %w", f.Session, serr)
		}
	case f.Continue:
		list, serr := client.Sessions(ctx, "")
		if serr != nil {
			if authFailed(serr) {
				return l, errAuthFailed
			}
			return l, fmt.Errorf("cannot list sessions: %w", serr)
		}
		if latest, ok := latestSession(list); ok {
			l.Start = append(l.Start,
				store.SessionUpdated{Data: wire.SessionData{Session: latest}},
				store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: latest.ID}})
		} else {
			toast(store.ToastInfo, "No session exists to continue in this project")
		}
	}

	// --model and --agent are checked against what the Core lists; an unknown
	// value keeps the active selection and shows a notice.
	var pick []func(*store.State)
	if f.Model != "" {
		ref, ok, merr := findModel(ctx, client, f.Model)
		switch {
		case merr != nil && authFailed(merr):
			return l, errAuthFailed
		case merr != nil:
			toast(store.ToastWarning, fmt.Sprintf("Could not check model %q: %v", f.Model, merr))
		case !ok:
			toast(store.ToastWarning, fmt.Sprintf("Unknown model %q; keeping the current model", f.Model))
		default:
			pick = append(pick, func(s *store.State) { s.Selection.Model = ref })
		}
	}
	if f.Agent != "" {
		name, ok, aerr := findAgent(ctx, client, f.Agent)
		switch {
		case aerr != nil && authFailed(aerr):
			return l, errAuthFailed
		case aerr != nil:
			toast(store.ToastWarning, fmt.Sprintf("Could not check agent %q: %v", f.Agent, aerr))
		case !ok:
			toast(store.ToastWarning, fmt.Sprintf("Unknown agent %q; keeping the current agent", f.Agent))
		default:
			pick = append(pick, func(s *store.State) { s.ActiveAgent = name })
		}
	}
	themeName := l.Theme.Theme().Name
	l.Init = func(s *store.State) {
		s.Theme.Name = themeName
		if s.Theme.Mode == "" {
			s.Theme.Mode = "dark"
		}
		for _, p := range pick {
			p(s)
		}
	}
	return l, nil
}

// lastUsedInit runs the launch Init (flags first), then puts the agent and
// model saved in last-used.json where the flags set none.
func lastUsedInit(files *statefiles.Store, init func(*store.State)) func(*store.State) {
	return func(s *store.State) {
		if init != nil {
			init(s)
		}
		if files == nil {
			return
		}
		var u app.LastUsed
		if files.Named("last-used").Load(&u) {
			app.ApplyLastUsed(s, u)
		}
	}
}

// errAuthFailed is the message of a rejected or missing credential. It never
// carries the credential.
var errAuthFailed = errors.New("authentication failed: the server did not accept the credential (set the server password in the Bellu configuration)")

func authFailed(err error) bool { return api.IsUnauthorized(err) }

// waitForInfo calls GET /api/info until it answers or ctx ends. A 401 stops at
// once.
func waitForInfo(ctx context.Context, c *api.Client, base string) (wire.Info, error) {
	var last error
	for {
		info, err := c.Info(ctx)
		if err == nil {
			return info, nil
		}
		if authFailed(err) {
			return wire.Info{}, errAuthFailed
		}
		last = err
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return wire.Info{}, errors.New("interrupted")
			}
			return wire.Info{}, fmt.Errorf("cannot connect to %s within %s: %w", base, tui.timeout, last)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// latestSession returns the top-level session with the greatest update time.
func latestSession(list []wire.SessionInfo) (wire.SessionInfo, bool) {
	var best wire.SessionInfo
	found := false
	for _, s := range list {
		if s.ParentID != "" {
			continue
		}
		if !found || s.TimeUpdated > best.TimeUpdated {
			best, found = s, true
		}
	}
	return best, found
}

// findModel resolves "provider/model" against the models the Core lists.
func findModel(ctx context.Context, c *api.Client, value string) (wire.ModelRef, bool, error) {
	pid, mid, ok := strings.Cut(value, "/")
	if !ok || pid == "" || mid == "" {
		return wire.ModelRef{}, false, nil
	}
	models, err := c.Models(ctx, "")
	if err != nil {
		return wire.ModelRef{}, false, err
	}
	for _, m := range models {
		if m.ProviderID == pid && m.ModelID == mid {
			return wire.ModelRef{ProviderID: pid, ModelID: mid}, true, nil
		}
	}
	return wire.ModelRef{}, false, nil
}

// findAgent resolves an agent name against the agents the Core lists.
func findAgent(ctx context.Context, c *api.Client, name string) (string, bool, error) {
	agents, err := c.Agents(ctx)
	if err != nil {
		return "", false, err
	}
	for _, a := range agents {
		if a.Name == name && !a.Hidden {
			return a.Name, true, nil
		}
	}
	return "", false, nil
}

// runTUIProgram enters the terminal after the Core answered and runs the
// program until it ends. Signals restore the terminal first, then stop the
// embedded Core, and exit with status 1.
func runTUIProgram(ctx context.Context, l tuiLaunch) int {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	guard := term.NewGuard(term.Config{Out: os.Stdout, Stderr: l.Env.stderr, LogDir: l.DataDir})
	sigs, stopNotify := term.NotifyExit()
	defer stopNotify()
	stopWatch := guard.WatchSignals(term.SignalConfig{Signals: sigs, OnSignal: func(os.Signal) { cancel(); l.Stop() }})
	defer stopWatch()

	es := &api.EventStream{BaseURL: l.Base, Doer: &http.Client{}, Auth: func(r *http.Request) {
		if l.Password != "" {
			r.SetBasicAuth(auth.Username, l.Password)
		}
	}}
	runner := newTUIRunner(l, os.Stdout, os.Getenv)
	if l.DataDir != "" {
		app.CrashLogDir = l.DataDir
	}
	m := app.New(app.Options{
		Registry: buildTUIRegistry(l, runner),
		Runner:   runner,
		Prefs:    l.Prefs,
		Events:   app.StartStream(runCtx, es),
		Context:  runCtx,
		Start:    l.Start,
		Prompt:   l.Prompt,
		Init:     lastUsedInit(l.Files, l.Init),
		Themes:   l.Themes.Lookup,
		// conhost keeps stray console writes of the embedded Core until a
		// full repaint, so one follows each tool or scan completion.
		RepaintAfterTools: runtime.GOOS == "windows" && l.Embedded && os.Getenv("BELLU_TUI_NO_REPAINT") == "",
		// The classic Windows console draws an empty box for many icons.
		ConsoleGlyphs: render.ConsoleGlyphsNeeded(runtime.GOOS, os.Getenv),
		// The agent and model last picked start the next run, so a new
		// session uses them rather than the Core default.
		OnLastUsed: func(u app.LastUsed) {
			if l.Files != nil {
				_ = l.Files.Named("last-used").Save(u)
			}
		},
	})
	if l.Logs != nil {
		l.Logs.Hold()
	}
	opts := programOptions(runtime.GOOS, os.Environ())
	traceOut, stopTrace := startTrace(l.DataDir)
	defer stopTrace()
	if traceOut != nil {
		opts = append(opts, tea.WithOutput(traceOut))
	}
	code := guard.Run(func() int {
		if _, err := tea.NewProgram(m, opts...).Run(); err != nil {
			fmt.Fprintln(l.Env.stderr, "error:", err)
			return exitFailure
		}
		return exitOK
	})
	// The terminal is restored here: the launch title, held logs, then the exit lines.
	if m.TitlePushed() && term.IsTerminal(os.Stdout) {
		fmt.Fprint(os.Stdout, term.PopTitleSeq)
	}
	if l.Logs != nil {
		l.Logs.Release()
	}
	st := m.State()
	sid := ""
	if st.Route.Kind == store.RouteSession {
		sid = st.Route.SessionID
	}
	tty := term.IsTerminal(os.Stdout)
	for _, line := range append(exitLines(sid, tty, l.CoreVersion, version), exitVersionLines(tty, version, readInstalledVersion)...) {
		fmt.Fprintln(os.Stdout, line)
	}
	// Quitting from the Error_Screen prints the crash log path (Requirement 21.113).
	for _, line := range crashExitLines(m) {
		fmt.Fprintln(l.Env.stderr, line)
	}
	return code
}

// newTUIRunner is the effect runner of the run. Terminal notifications go to
// out (Requirement 13.10).
func newTUIRunner(l tuiLaunch, out io.Writer, getenv func(string) string) *app.Runner {
	r := &app.Runner{API: l.Client, Notify: tuiNotifier(out, getenv)}
	registerAttention(r, term.SoundPlayer{Bell: out}, out)
	return r
}

// tuiNotifier returns the terminal notification of the run (Requirement 13.10):
// a bell plus one OSC notification, written in one call so it never splits a
// frame. The store decides whether to notify (enabled and terminal unfocused).
func tuiNotifier(out io.Writer, getenv func(string) string) func(title, body string) {
	return func(title, body string) {
		var b bytes.Buffer
		if err := term.Notify(&b, getenv, title, body); err == nil {
			_, _ = out.Write(b.Bytes())
		}
	}
}

// tuiProfile is the color profile of the run: the loaded theme, the dark
// mode, the terminal color depth and NO_COLOR.
func tuiProfile(l tuiLaunch, getenv func(string) string) theme.Profile {
	p := theme.Profile{Mode: theme.Dark, Depth: tuiDepth(getenv), NoColor: theme.NoColor(getenv)}
	if l.Theme != nil {
		p.Theme = l.Theme.Theme()
	}
	return p
}

// programOptions are the Bubble Tea options of the run. Windows consoles set
// no TERM, and the renderer then knows no absolute cursor moves (CHA, VPA,
// ECH): it walks the cursor with relative steps, and one step the console
// handles differently shifts the rest of the line, which drew rows at the
// left edge in cmd.exe. Windows 10 consoles and Windows Terminal handle the
// xterm sequences, so the renderer is told it runs in one.
func programOptions(goos string, environ []string) []tea.ProgramOption {
	if goos != "windows" {
		return nil
	}
	for _, kv := range environ {
		if strings.HasPrefix(kv, "TERM=") && len(kv) > len("TERM=") {
			return nil
		}
	}
	return []tea.ProgramOption{tea.WithEnvironment(append(append([]string(nil), environ...), "TERM=xterm-256color"))}
}

// tuiDepth picks the color depth from COLORTERM and TERM.
func tuiDepth(getenv func(string) string) theme.Depth {
	switch ct := strings.ToLower(getenv("COLORTERM")); {
	case ct == "truecolor" || ct == "24bit":
		return theme.Truecolor
	}
	t := getenv("TERM")
	if t == "" && runtime.GOOS == "windows" {
		// Windows consoles set no TERM; since Windows 10 they draw 24-bit color.
		return theme.Truecolor
	}
	switch {
	case strings.Contains(t, "256color"):
		return theme.Color256
	case t == "" || t == "dumb" || t == "linux" || t == "vt100":
		return theme.Color16
	}
	return theme.Truecolor
}

// tuiConfigPaths lists the configuration files of the run for the status dialog.
func tuiConfigPaths() []string {
	dir, err := config.ConfigDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(dir, "bellu.json")}
}

// buildTUIRegistry returns the view registry of the run and registers the
// effect handlers on runner (nil in tests that only inspect routes).
func buildTUIRegistry(l tuiLaunch, runner *app.Runner) *app.Registry {
	reg := app.NewRegistry()
	prof := tuiProfile(l, os.Getenv)
	dir, _ := os.Getwd()
	scope := home.Scope{Path: dir}
	if runner == nil {
		runner = &app.Runner{}
	}

	ctrl := home.NewController(l.Client, scope, nil)
	ctrl.Register(runner)
	composerui.NewController(l.Client, nil).Register(runner)
	composerui.InstallFrecency(l.Files, dir)
	home.Register(reg, home.New(ctrl, home.Options{
		Version: version, Path: dir, Scope: scope,
		ProviderDialog: app.DialogProvider, NoColor: prof.NoColor,
	}))

	session.Register(reg, session.Deps{Files: l.Files, Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: l.Client, Dir: dir})

	app.RegisterCoreDialogs(reg, app.CoreDialogs{CustomThemes: l.Themes.Names, ThemeFailures: l.Themes.Failures})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: l.Client, ConfigPaths: tuiConfigPaths})
	pe := app.RegisterProviderDialogs(reg, runner, l.Client)
	pe.Browser = func(u string) error { return term.OpenURL(term.OpenEnv{GOOS: runtime.GOOS}, u) }
	pe.Clipboard = app.CopyText
	pe.Remote = func() bool { return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" }
	app.RegisterShellEffects(runner, app.ShellEffects{})
	app.RegisterExtendedDialogs(reg, runner, app.ExtendedDialogs{API: l.Client, Stash: l.Files, NoColor: func() bool { return prof.NoColor }})

	app.RegisterPanels(reg, app.Panels{Profile: prof})
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: l.Client, Dial: app.DialTerminal(l.Client)})
	// The effects of the dialogs of Requirement 21 and the pins of the state
	// files are set here, so the root does not swap its runner at the first message.
	if l.Client != nil {
		app.RegisterDialogEffects21(runner, l.Client)
		app.RegisterSidebarMCPEffects(runner, l.Client)
	}
	if l.Files != nil {
		dialogs.SetPinStore(l.Files.Pins())
	}
	app.RegisterDiffEffects(runner, l.Client)

	pages.Register(reg, pages.Options{NoColor: prof.NoColor})
	routes.Install(reg)
	app.RegisterPageEffects(runner, l.Client)
	return reg
}
