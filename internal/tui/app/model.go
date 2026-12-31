package app

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Dialog kinds the root opens for its own shortcuts. Later tasks register a
// factory for each in the Registry. Other dialogs use kinds of their own.
const (
	DialogPalette       store.DialogKind = "palette"
	DialogHelp          store.DialogKind = "help"
	DialogMigrationNote store.DialogKind = "migration_note"
	DialogSessions      store.DialogKind = "sessions"
	DialogModels        store.DialogKind = "models"
	DialogAgents        store.DialogKind = "agents"
	DialogThemes        store.DialogKind = "themes"
	DialogStatus        store.DialogKind = "status"
)

// Options configure a Model.
type Options struct {
	// Registry holds the views; nil means an empty one (placeholders only).
	Registry *Registry
	// Runner executes effects; nil drops every effect.
	Runner EffectRunner
	// Prefs are the preferences applied before the first frame.
	Prefs prefs.Prefs
	// Events delivers raw api messages (api.EventMsg, api.StreamConnMsg,
	// api.UnknownEvent); nil disables the stream.
	Events <-chan any
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
	// Context is cancelled when the program ends; nil uses context.Background.
	Context context.Context
	// Start holds messages applied before the first frame, in order: the
	// launch route, notices.
	Start []any
	// Prompt is placed in the Composer without being sent; the cursor is at
	// its end (Requirement 1.7).
	Prompt string
	// Editor edits text in the external editor and returns the saved text.
	// nil runs the program named by EDITOR with the terminal suspended.
	Editor func(text string) (string, error)
	// Getenv reads environment variables; nil uses os.Getenv.
	Getenv func(string) string
	// Init adjusts the initial state (active agent, model selection, theme).
	Init func(*store.State)
	// OnLastUsed is called when the active agent, the model selection or the
	// recent models change, so they can be saved for the next run.
	OnLastUsed func(LastUsed)
	// Themes returns the custom theme of that name, or nil. It lets a theme
	// chosen in the theme dialog, or saved in the preferences, repaint every
	// view (Requirement 2.9).
	Themes func(name string) *theme.Theme
	// GOOS names the platform for the suspend command; empty uses runtime.GOOS.
	GOOS string
	// RepaintAfterTools forces one full repaint when a tool part completes or
	// a scan finishes. The launcher sets it on Windows when the TUI started
	// the embedded Core (Requirements 2.5, 3.8).
	RepaintAfterTools bool
	// ConsoleGlyphs replaces the characters the classic Windows console
	// draws as empty boxes (render.ConsoleSafe). The launcher sets it in
	// cmd.exe and PowerShell consoles, not in Windows Terminal.
	ConsoleGlyphs bool
}

// Internal messages.
type (
	frameTick  struct{}
	leaderTick struct{}
	draftTick  struct{}
	// editDone carries the result of the external editor.
	editDone struct {
		text string
		err  error
	}
	// effectDone carries the messages an effect produced.
	effectDone struct{ msgs []any }
	// eventIn carries one message of the Event_Stream.
	eventIn struct{ v any }
)

// command is a side effect the model asks its driver to perform. The tea
// adapter turns commands into tea.Cmds; the headless driver runs them inline.
type command struct {
	effect *store.Effect // run an effect
	frame  time.Duration // delay of the frame tick when isTick is set
	leader bool          // schedule a leader expiry tick
	wait   bool          // wait for the next Event_Stream message
	quit   bool
	isTick bool    // schedule a frame tick after frame
	draft  bool    // schedule a draft tick
	edit   *string // open the external editor on this text
	// raw is written to the terminal as is (title sequences).
	raw string
	// suspend stops the process with SIGTSTP (Bubble Tea restores the terminal).
	suspend bool
	// clear forces a full repaint (tea.ClearScreen).
	clear bool
}

// Model is the Bubble Tea root model. It owns no business state: everything
// the UI shows lives in store.State and changes only through store.Reduce.
type Model struct {
	onLastUsed   func(LastUsed)
	lastUsed     LastUsed
	lastUsedSeen bool
	st           store.State
	reg          *Registry
	runner       EffectRunner
	res          keys.Resolved
	mach         *keys.Machine
	co           *Coalescer
	live         []*DialogEntry
	comp         *composer.Input
	editFn       func(string) (string, error)
	getenv       func(string) string

	cycleWant  int
	draftUntil time.Time
	draftArmed bool
	// whichRows fills the Which_Key_Panel row by row instead of column by
	// column; whichPreview shows the pending leader key in the footer.
	whichRows    bool
	whichPreview bool
	now          func() time.Time
	ctx          context.Context
	events       <-chan any
	frame        string
	diags        []keys.Diagnostic
	quit         bool
	init         []any

	tabs        Tabs
	goos        string
	title       string
	titlePushed bool
	mx          mouseExt // wheel burst, drag selection, pane focus (mouse_*.go)

	// scr holds the splash, the Error_Screen and the other screens of task 22.9
	// (startup.go).
	scr *screensState
	// repaint decides the full repaints after tool or scan completion.
	repaint repaintGuard
	// conGlyphs swaps characters the Windows console cannot draw (Options.ConsoleGlyphs).
	conGlyphs bool
}

var _ tea.Model = (*Model)(nil)

// New creates the root model. Key overrides in opts.Prefs are resolved here;
// invalid or conflicting ones are reported as warning toasts on start.
func New(opts Options) *Model {
	reg := opts.Registry
	if reg == nil {
		reg = NewRegistry()
	}
	reg.installExt()

	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	user := map[keys.Action][]string{}
	for name, list := range opts.Prefs.Keybindings {
		user[keys.Action(name)] = list
	}
	if l := opts.Prefs.Leader; l != "" && l != "ctrl+x" {
		if _, set := user[keys.ActLeader]; !set {
			user[keys.ActLeader] = []string{l}
		}
	}
	res, diags := keys.Resolve(keys.Defaults(), user)
	m := &Model{
		onLastUsed: opts.OnLastUsed,
		st:         store.NewState(),
		reg:        reg,
		runner:     opts.Runner,
		res:        res,
		mach:       keys.NewMachine(res, now),
		co:         NewCoalescer(FrameInterval),
		comp:       composer.NewInput(),
		editFn:     opts.Editor,
		getenv:     opts.Getenv,
		now:        now,
		ctx:        ctx,
		events:     opts.Events,
		diags:      diags,
		tabs:       NewTabs(),
		goos:       opts.GOOS,
		repaint:    repaintGuard{enabled: opts.RepaintAfterTools},
		conGlyphs:  opts.ConsoleGlyphs,
	}
	if m.goos == "" {
		m.goos = runtime.GOOS
	}
	if m.getenv == nil {
		m.getenv = os.Getenv
	}
	m.st.Prefs = opts.Prefs
	m.mach.SetTimeout(m.leaderTimeout())
	if opts.Init != nil {
		opts.Init(&m.st)
	}
	// The choice the run starts with is not reported back as a change.
	m.lastUsed, m.lastUsedSeen = lastUsedOf(&m.st), true
	if opts.Prompt != "" {
		m.comp.SetText(opts.Prompt)
	}
	m.init = append(m.init, opts.Start...)
	for _, d := range diags {
		m.init = append(m.init, store.ToastShown{Level: store.ToastWarning, Text: d.Message, At: now().UnixMilli()})
	}
	m.initScreens(opts)
	return m
}

// State returns the current UI state.
func (m *Model) State() store.State { return m.st }

// Composer returns the Composer buffer owned by the root.
func (m *Model) Composer() *composer.Buffer { return m.comp.Buffer }

// Input returns the Composer with its chips.
func (m *Model) Input() *composer.Input { return m.comp }

// Diagnostics returns the key configuration problems found at startup.
func (m *Model) Diagnostics() []keys.Diagnostic { return m.diags }

// Quitting reports whether the model asked to quit.
func (m *Model) Quitting() bool { return m.quit }

// Frame returns the last drawn frame as styled text.
func (m *Model) Frame() string { return m.frame }

func (m *Model) env() Env {
	return Env{State: m.st, Keys: m.res, Composer: m.comp.Buffer, Input: m.comp, Now: m.now(), LeaderPending: m.mach.IsArmed()}
}

// leaderTimeout is the configured leader timeout (Requirement 6.8, 11.1).
func (m *Model) leaderTimeout() time.Duration {
	return time.Duration(m.st.Prefs.LeaderTimeoutMS()) * time.Millisecond
}

func (m *Model) nowMS() int64 { return m.now().UnixMilli() }

// ---- tea.Model ----

// Init loads the session list and starts reading the Event_Stream.
func (m *Model) Init() tea.Cmd { return m.toTea(m.start()) }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.toTea(m.apply(msg))
}

// View implements tea.Model. It returns the frame drawn by the last frame tick,
// so bursts of messages cost one render per FrameInterval (Requirement 17.3).
func (m *Model) View() tea.View {
	if m.frame == "" && !m.co.Dirty() {
		m.frame = m.safeRender()
	}
	frame := m.frame
	if m.conGlyphs {
		frame = render.ConsoleSafe(frame)
	}
	v := tea.NewView(frame)
	v.AltScreen = true
	v.ReportFocus = true
	if m.st.Prefs.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func (m *Model) toTea(cmds []command) tea.Cmd {
	var out []tea.Cmd
	for _, c := range cmds {
		switch {
		case c.effect != nil:
			e := *c.effect
			if run, ok := m.screenEffect(e); ok {
				out = append(out, func() tea.Msg { return effectDone{msgs: run()} })
				continue
			}
			if m.runner == nil {
				continue
			}
			out = append(out, func() tea.Msg { return effectDone{msgs: m.runner.Run(m.ctx, e)} })
		case c.isTick:
			out = append(out, tea.Tick(c.frame, func(time.Time) tea.Msg { return frameTick{} }))
		case c.leader:
			out = append(out, tea.Tick(m.mach.Timeout(), func(time.Time) tea.Msg { return leaderTick{} }))
		case c.draft:
			out = append(out, tea.Tick(DraftTickInterval, func(time.Time) tea.Msg { return draftTick{} }))
		case c.edit != nil:
			out = append(out, m.editCmd(*c.edit))
		case c.wait:
			if ch := m.events; ch != nil {
				out = append(out, func() tea.Msg {
					select {
					case v, ok := <-ch:
						if !ok {
							return nil
						}
						return eventIn{v}
					case <-m.ctx.Done():
						return nil
					}
				})
			}
		case c.suspend:
			if c.raw != "" {
				out = append(out, tea.Sequence(tea.Raw(c.raw), tea.Suspend))
			} else {
				out = append(out, tea.Suspend)
			}
		case c.raw != "":
			out = append(out, tea.Raw(c.raw))
		case c.quit:
			out = append(out, tea.Quit)
		case c.clear:
			out = append(out, tea.ClearScreen)
		}
	}
	return tea.Batch(out...)
}

// StartStream runs the Event_Stream in a goroutine and returns the channel to
// pass as Options.Events. The channel closes when ctx ends.
func StartStream(ctx context.Context, es *api.EventStream) <-chan any {
	ch := make(chan any, 64)
	go func() {
		defer close(ch)
		_ = es.Run(ctx, ch)
	}()
	return ch
}

// ---- message handling ----

// start returns the commands of program start.
func (m *Model) start() []command {
	q := &queue{}
	cmds := []command{{wait: true}}
	q.msgs = append(q.msgs, m.init...)
	m.init = nil
	cmds = append(cmds, m.effects(store.NewEffect(store.EffLoadSessions))...)
	cmds = append(cmds, m.effects(startEffects()...)...)
	cmds = append(cmds, m.screenStart()...)
	return append(cmds, m.drain(q)...)
}

type queue struct {
	msgs []any
	cmds []command
}

func (m *Model) effects(es ...store.Effect) []command {
	var out []command
	for i := range es {
		e := es[i]
		if e.Kind == store.EffQuit {
			out = append(out, command{quit: true})
			continue
		}
		out = append(out, command{effect: &e})
	}
	return out
}

// apply handles one message and every message it causes, and returns the
// commands the driver must run.
func (m *Model) apply(msg any) (cmds []command) {
	if m.scr != nil {
		if m.scr.crash != nil {
			return m.crashApply(msg)
		}
		defer func() {
			if r := recover(); r != nil {
				m.recovered(r)
				cmds = nil
				if _, ok := msg.(eventIn); ok {
					cmds = []command{{wait: true}} // keep reading the Event_Stream
				}
			}
		}()
	}
	cmds = m.drain(&queue{msgs: []any{msg}})
	m.noteLastUsed()
	return m.afterApply(cmds)
}

func (m *Model) drain(q *queue) []command {
	dirty := false
	for len(q.msgs) > 0 {
		next := q.msgs[0]
		q.msgs = q.msgs[1:]
		switch nv := next.(type) {
		case frameTick:
			if m.co.Tick(m.now()) {
				m.frame = m.render()
			}
			continue
		case eventIn:
			// The wrapper itself changes nothing visible; its payload decides.
			q.cmds = append(q.cmds, command{wait: true})
			q.msgs = append(q.msgs, nv.v)
			continue
		case api.EventMsg:
			if m.repaint.needRepaint(nv) {
				q.cmds = append(q.cmds, command{clear: true})
			}
			// A heartbeat must not cost a frame (Requirement 17.4).
			if sm, ok := store.FromAPI(next, m.nowMS()); ok {
				if _, hb := sm.(store.ServerHeartbeat); hb {
					m.reduce(q, sm)
					continue
				}
			}
			m.handle(q, next)
			dirty = true
			continue
		case store.ServerHeartbeat, store.UnknownEvent, nil:
			// no visible change
			if next != nil {
				m.reduce(q, next.(store.Msg))
			}
			continue
		}
		track := composerMsg(next)
		before := ""
		if track {
			before = m.comp.Text()
		}
		m.handle(q, next)
		if track {
			m.noteComposer(q, before)
		}
		dirty = true
	}
	if dirty {
		if arm, d := m.co.MarkDirty(m.now()); arm {
			q.cmds = append(q.cmds, command{isTick: true, frame: d})
		}
		q.cmds = append(q.cmds, m.titleCommands()...)
	}
	return q.cmds
}

func (m *Model) push(q *queue, out Outcome) {
	q.msgs = append(q.msgs, out.Msgs...)
	q.cmds = append(q.cmds, m.effects(out.Effects...)...)
}

func (m *Model) reduce(q *queue, sm store.Msg) {
	var effs []store.Effect
	m.st, effs = store.Reduce(m.st, sm)
	q.cmds = append(q.cmds, m.effects(effs...)...)
}

func (m *Model) handle(q *queue, msg any) {
	if m.extMessage(q, msg) {
		return
	}
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		q.msgs = append(q.msgs, store.Resized{Size: store.Size{Width: v.Width, Height: v.Height}})
	case tea.FocusMsg:
		q.msgs = append(q.msgs, store.FocusChanged{Focused: true})
	case tea.BlurMsg:
		q.msgs = append(q.msgs, store.FocusChanged{Focused: false})
	case tea.KeyPressMsg:
		m.key(q, toKey(v))
	case tea.PasteMsg:
		m.key(q, dialogs.Key{Text: v.Content})
	case tea.MouseClickMsg:
		if mm := tea.Mouse(v); mm.Button == tea.MouseLeft {
			m.mouse(q, dialogs.Mouse{X: mm.X, Y: mm.Y})
		}
	case tea.MouseWheelMsg:
		mm := tea.Mouse(v)
		switch mm.Button {
		case tea.MouseWheelUp:
			m.mouse(q, dialogs.Mouse{X: mm.X, Y: mm.Y, Wheel: -1, Rows: m.wheelRows()})
		case tea.MouseWheelDown:
			m.mouse(q, dialogs.Mouse{X: mm.X, Y: mm.Y, Wheel: 1, Rows: m.wheelRows()})
		}
	case tea.ResumeMsg:
		m.resumed()
	case StashPushed:
		m.stashed(q, v)
	case StashPopped:
		m.stashPopped(q, v)
	case leaderTick:
		m.mach.Tick()
	case draftTick:
		m.draftArmed = false
		m.offer(q, DraftTick{})
		if m.now().Before(m.draftUntil) {
			m.armDraft(q)
		}
	case editDone:
		if !m.editReturn(q, v) {
			m.editFinished(q, v)
		}
	case EditRequest:
		m.beginEdit(q, v)
	case effectDone:
		q.msgs = append(q.msgs, v.msgs...)
	case eventIn:
		q.cmds = append(q.cmds, command{wait: true})
		q.msgs = append(q.msgs, v.v)
	case RunAction:
		m.runAction(q, v.Action)
	case store.Resized:
		m.st.Size = v.Size
		if len(m.live) > 0 {
			// Dialogs that follow the terminal size (the terminal panel) learn the new inner size.
			d := m.layout().Dialog
			m.forwardToDialogs(q, dialogs.Resized{Cols: max(d.W-4, 0), Rows: max(d.H-2, 0)})
		}
	case store.FocusChanged:
		m.st.Focused = v.Focused
	case store.Navigate:
		m.navigate(q, v.Route)
	case store.DialogOpened:
		m.openDialog(q, v.Dialog)
	case store.DialogClosed:
		m.popDialog()
	case store.Msg:
		m.reduce(q, v)
	default:
		if m.pageMessage(q, msg) {
			return
		}
		if m.dialogMessage(q, msg) {
			return
		}
		if sm, ok := store.FromAPI(msg, m.nowMS()); ok {
			m.handleStoreMsg(q, sm)
			return
		}
		for _, mv := range m.reg.messageViews() {
			m.push(q, mv.Message(m.env(), msg))
		}
	}
}

func (m *Model) handleStoreMsg(q *queue, sm store.Msg) {
	// Event times are stamped here so Reduce stays pure.
	q.msgs = append(q.msgs, sm)
}

// navigate switches the route. Opening a session that is not loaded asks for
// its messages. The reducer does not handle Navigate, so the root does.
func (m *Model) navigate(q *queue, r store.Route) {
	if m.st.Route == r {
		return
	}
	m.offer(q, RouteChange{From: m.st.Route, To: r})
	m.st.Route = r
	if r.Kind == store.RouteSession {
		m.tabs.Open(r.SessionID)
		m.tabActivated(r.SessionID)
	}
	q.cmds = append(q.cmds, m.effects(pageEnterEffects(r)...)...)
	if r.Kind == store.RouteSession {
		if ss := m.st.Sessions[r.SessionID]; ss == nil || ss.Loading == store.LoadNone || ss.Loading == store.LoadFailed {
			q.cmds = append(q.cmds, m.effects(store.NewEffect(store.EffLoadMessages, "session_id", r.SessionID),
				store.NewEffect(EffSessionLoadTimer, "session_id", r.SessionID))...)
		}
	}
}

// ---- dialogs ----

func (m *Model) openDialog(q *queue, d store.DialogState) {
	f, ok := m.reg.dialog(d.Kind)
	if !ok {
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastWarning, Text: "This dialog is not available yet: " + string(d.Kind), At: m.nowMS()})
		return
	}
	m.st.Dialogs = append(append([]store.DialogState(nil), m.st.Dialogs...), d)
	e := f(m.env(), d)
	if e == nil || e.Dialog == nil {
		m.st.Dialogs = m.st.Dialogs[:len(m.st.Dialogs)-1]
		return
	}
	m.live = append(m.live, e)
	m.mach.Reset()
	m.drainDialog(q, e.Dialog)
}

func (m *Model) popDialog() *DialogEntry {
	n := len(m.live)
	if n == 0 {
		return nil
	}
	e := m.live[n-1]
	m.live = m.live[:n-1]
	m.st.Dialogs = append([]store.DialogState(nil), m.st.Dialogs[:len(m.st.Dialogs)-1]...)
	return e
}

func (m *Model) dialogResult(q *queue, r dialogs.Result) {
	if n := len(m.live); n > 0 {
		m.drainDialog(q, m.live[n-1].Dialog)
	}
	if !r.Done {
		return
	}
	e := m.popDialog()
	if e != nil && e.Done != nil {
		m.push(q, e.Done(m.env(), r))
	}
}

// ---- keys ----

func (m *Model) routeContext() keys.Context {
	switch m.st.Route.Kind {
	case store.RouteHome:
		return keys.CtxHome
	case store.RouteSession:
		return keys.CtxSession
	}
	return keys.CtxGlobal
}

func (m *Model) key(q *queue, k dialogs.Key) {
	// esc closes the error card before it does anything else.
	if _, _, shown := m.errorCard(m.layout().Body.W, m.layout().Body.H); shown && k.Is("esc") {
		m.dismissErrors(q)
		return
	}
	// A dialog takes every key (Requirement 12.7).
	if n := len(m.live); n > 0 {
		if terminalOpen(m.env()) && k.Chord.Key != "" {
			// The terminal panel is a pane in the reference: leader
			// sequences of the Session context still work over it.
			switch r := m.mach.HandleLeaderDialog(keys.CtxSession, k.Chord); r.Outcome {
			case keys.Run:
				m.runAction(q, r.Action)
				return
			case keys.Armed:
				q.cmds = append(q.cmds, command{leader: true})
				return
			case keys.Cancelled:
				return
			}
		}
		res := m.mach.Handle(keys.CtxDialog, k.Chord)
		k.Action = res.Action
		m.dialogResult(q, m.live[n-1].Dialog.Key(k))
		return
	}
	if k.Chord.Key == "" {
		if _, gone := m.missingDir(); !gone {
			m.viewKey(q, k) // paste or multi-rune input
		}
		return
	}
	if m.size().Show() {
		// The size warning is showing: only the exit action works.
		if r := m.mach.Handle(keys.CtxGlobal, k.Chord); r.Outcome == keys.Run && r.Action == keys.ActExit {
			m.runAction(q, r.Action)
		}
		return
	}
	if m.mach.IsArmed() {
		// The which-key chords work while the leader is pending and keep the
		// pending state (Requirement 6.7, 6.11).
		if a, ok := m.res.Lookup(m.routeContext(), keys.KeySeq{Chord: k.Chord}); ok && keys.IsWhichKeyAction(a) {
			m.runAction(q, a)
			return
		}
	}
	if m.composerClipboardKey(q, k) {
		return
	}
	r := m.mach.Handle(m.routeContext(), k.Chord)
	switch r.Outcome {
	case keys.Run:
		m.runAction(q, m.chordAction(r.Action))
	case keys.Armed:
		q.cmds = append(q.cmds, command{leader: true})
	case keys.Forward:
		if _, gone := m.missingDir(); gone {
			m.missingDirKey(q, k.Chord, k.Text)
			return
		}
		m.viewKey(q, k)
	}
}

func (m *Model) viewKey(q *queue, k dialogs.Key) {
	m.push(q, m.reg.view(m.st.Route).Key(m.env(), k))
}

func (m *Model) size() term.Gate { return term.Gate{Cols: m.st.Size.Width, Rows: m.st.Size.Height} }

var rootDialogs = map[keys.Action]store.DialogKind{
	keys.ActPalette:       DialogPalette,
	keys.ActHelp:          DialogHelp,
	keys.ActMigrationNote: DialogMigrationNote,
	keys.ActSessionList:   DialogSessions,
	keys.ActModelList:     DialogModels,
	keys.ActAgentList:     DialogAgents,
	keys.ActThemeList:     DialogThemes,
	keys.ActStatus:        DialogStatus,
}

// sharedChord maps a contextual action to the action that shares its chord in
// the global context. The reference chords ctrl+c, ctrl+d, ctrl+p, ctrl+f and
// down mean one thing in the Composer or the Session_View and another
// elsewhere. The key machine resolves the contextual action first; when the
// view does not apply it (empty Composer, no suggestions, no permission
// prompt), the root runs the global action instead.
var sharedChord = map[keys.Action]keys.Action{
	keys.ActComposerClear:      keys.ActExit,
	keys.ActComposerDeleteChar: keys.ActExit,
	keys.ActAutocompletePrev:   keys.ActPalette,
	keys.ActPermFullscreen:     keys.ActComposerMoveRight,
	keys.ActSubagentPicker:     keys.ActHistoryNext,
}

// chordAction returns the action a resolved chord runs. The chords up and
// down are the Session_View's parent and subagent chords only while the
// session is part of a session tree; otherwise they keep their global meaning
// (history).
func (m *Model) chordAction(a keys.Action) keys.Action {
	if m.st.Route.Kind != store.RouteSession {
		return a
	}
	id := m.st.Route.SessionID
	parent, hasKids := "", false
	for _, x := range m.st.SessionList {
		if x.ID == id {
			parent = x.ParentID
		}
		if x.ParentID == id {
			hasKids = true
		}
	}
	if ss := m.st.Sessions[id]; ss != nil && ss.Meta.ParentID != "" {
		parent = ss.Meta.ParentID
	}
	switch a {
	case keys.ActBackToParent:
		if parent == "" {
			return keys.ActHistoryPrev
		}
	case keys.ActSubagentPicker:
		// On an empty prompt `down` opens the Composer top slot, which the
		// Session_View does for the history action (Requirement 8.7).
		if m.comp != nil && m.comp.Len() == 0 || parent == "" && !hasKids {
			return keys.ActHistoryNext
		}
	}
	return a
}

// runAction runs a shortcut action. The root owns exit, home and the dialogs
// it opens; everything else goes to the current view.
func (m *Model) runAction(q *queue, a keys.Action) {
	switch a {
	case keys.ActExit:
		m.offer(q, DraftFlush{})
		q.cmds = append(q.cmds, command{quit: true})
		return
	case keys.ActHome:
		m.navigate(q, store.Route{Kind: store.RouteHome})
		return
	case keys.ActSessionNew:
		// The Session_View creates the session through the Core; other routes go Home.
		if _, gone := m.missingDir(); m.st.Route.Kind == store.RouteSession && !gone {
			if out, handled := m.reg.view(m.st.Route).Action(m.env(), a); handled {
				m.push(q, out)
				return
			}
		}
		m.navigate(q, store.Route{Kind: store.RouteHome})
		return
	}
	if r, ok := navRoutes[a]; ok {
		m.navigate(q, r)
		return
	}
	if s := homeSidebar(); s != nil && a == keys.ActSidebar && m.st.Route.Kind == store.RouteHome {
		s.HomeSidebarToggle(m.env())
		return
	}
	if kind, ok := rootDialogs[a]; ok {
		if n := len(m.st.Dialogs); n > 0 && m.st.Dialogs[n-1].Kind == kind {
			return
		}
		m.openDialog(q, store.DialogState{Kind: kind})
		return
	}
	if a == keys.ActEditor {
		m.openEditor(q)
		return
	}
	if m.shellAction(q, a) {
		return
	}
	if _, gone := m.missingDir(); gone {
		if a == keys.ActSubmit || a == keys.ActInterrupt {
			m.navigate(q, store.Route{Kind: store.RouteHome})
		}
		return // no prompt or tool call starts in a missing directory (Requirement 20.52)
	}
	if m.extAction(q, a) {
		return
	}
	if out, handled := m.reg.view(m.st.Route).Action(m.env(), a); handled {
		m.push(q, out)
		return
	}
	if fb, ok := sharedChord[a]; ok {
		m.runAction(q, fb)
		return
	}
	if k := m.st.Route.Kind; k == store.RouteHome || k == store.RouteSession {
		switch a {
		case keys.ActAgentNext:
			m.cycleAgent(q, 1)
		case keys.ActAgentPrev:
			m.cycleAgent(q, -1)
		case keys.ActModelCycle:
			m.cycleModel(q, 1)
		case keys.ActModelCycleRev:
			m.cycleModel(q, -1)
		}
	}
}

// ---- mouse ----

func (m *Model) mouse(q *queue, ev dialogs.Mouse) {
	if !m.st.Prefs.Mouse || m.size().Show() {
		return // mouse disabled: ignore every mouse event (Requirement 12.11)
	}
	lay := m.layout()
	// A click on the error card closes it.
	if r, _, ok := m.errorCard(lay.Body.W, lay.Body.H); ok && !ev.Release && ev.Wheel == 0 {
		if y := ev.Y - lay.Body.Y; y >= r.Y && y < r.Y+r.H && ev.X >= r.X && ev.X < r.X+r.W {
			m.dismissErrors(q)
			return
		}
	}
	if n := len(m.live); n > 0 {
		d := lay.Dialog
		ev.X, ev.Y = ev.X-d.X-2, ev.Y-d.Y-1
		if mh, ok := m.live[n-1].Dialog.(dialogs.MouseHandler); ok && ev.X >= 0 && ev.Y >= 0 && ev.X < d.W-4 && ev.Y < d.H-2 {
			m.dialogWheel(q, mh, ev)
		}
		return
	}
	if m.hitRegion(q, lay, ev) {
		return
	}
	if ev.Y < lay.Body.Y || ev.Y >= lay.Body.Y+lay.Body.H {
		return
	}
	ev.Y -= lay.Body.Y
	if !m.insetMouse(lay, &ev) {
		return
	}
	if sh := m.stripH(lay); sh > 0 {
		if ev.Y < sh {
			if ev.Y != 0 {
				return
			}
			// A click on a tab of the strip switches to its session.
			if !ev.Release && ev.Wheel == 0 {
				_, spans := TabStripSpans(m.tabs, m.st, lay.Body.W)
				items := scopedTabs(m.tabs, m.st).Items
				for _, sp := range spans {
					if ev.X >= sp.X0 && ev.X < sp.X1 && sp.Index < len(items) {
						if ev.X == sp.Close {
							m.closeTab(q, items[sp.Index])
							return
						}
						m.navigate(q, store.Route{Kind: store.RouteSession, SessionID: items[sp.Index]})
						return
					}
				}
			}
			return
		}
		ev.Y -= sh
	}
	// The Home sidebar takes the cells on the left; the view gets the rest.
	if sw := m.homeSidebarW(lay.Body.W); sw > 0 {
		if ev.X < sw {
			m.push(q, homeSidebar().HomeSidebarMouse(m.env(), ev))
			return
		}
		ev.X -= sw
	}
	if mv, ok := m.reg.view(m.st.Route).(MouseView); ok {
		m.push(q, mv.Mouse(m.env(), ev))
	}
}

func (m *Model) layout() Layout {
	return m.layoutFor(m.st.Size.Width, m.st.Size.Height)
}

// toKey converts a Bubble Tea key press to the key shape of dialogs and keys.
// Printable text keeps its case ("M" is the chord "M", not shift+m).
func toKey(p tea.KeyPressMsg) dialogs.Key {
	k := tea.Key(p)
	out := dialogs.Key{Text: k.Text}
	if k.Mod&^tea.ModShift == 0 && k.Text != "" {
		switch {
		case k.Text == " ":
			out.Chord = keys.Chord{Key: "space"}
		case utf8.RuneCountInString(k.Text) == 1:
			out.Chord = keys.Chord{Key: k.Text}
		}
		return out
	}
	if c, err := keys.ParseChord(k.Keystroke()); err == nil {
		out.Chord = c
	}
	return out
}

// ---- rendering ----

func (m *Model) render() string {
	w, h := m.st.Size.Width, m.st.Size.Height
	if w <= 0 || h <= 0 {
		return ""
	}
	if f, ok := m.screenFrame(); ok {
		return f
	}
	g := term.Gate{Cols: w, Rows: h}
	if g.Show() {
		// The state is untouched while the warning shows (Requirement 14.9).
		lines := render.Wrap(g.Warning(), w)
		if len(lines) > h {
			lines = lines[:h]
		}
		return strings.Join(lines, "\n")
	}
	lay := m.layoutFor(w, h)
	rows := m.bodyRows(lay)
	if n := len(m.live); n > 0 && lay.Dialog.W > 0 {
		dialogs.SetStyle(m.st)
		overlayDialog(rows, lay, m.live[n-1].Dialog, m.st.Theme.Colors, m.st.Theme.Mode == "light")
	}
	overlayToasts(rows, lay, visibleToasts(m.st.Toasts))
	m.overlayErrorCard(rows, lay)
	if comps := m.mach.Pending(); len(comps) > 0 && len(m.live) == 0 {
		overlayWhichKey(rows, comps, lay.Body.W, m.whichRows) // Requirement 20.20
	}
	m.applyOverlays(rows, lay)
	m.paneOverlay(rows, lay)
	m.selectionOverlay(rows, lay)
	if lay.Footer.H > 0 { // none in full body mode
		rows = append(rows, m.footer(w))
	}
	return strings.Join(rows, "\n")
}

// bodyRows draws the view of the route: the missing directory screen, or the
// view below the Session_Tab strip when more than one session is open.
func (m *Model) bodyRows(lay Layout) []string {
	return m.layoutBody(lay, m.routeRows)
}

// routeRows draws the route body for a w x h area.
func (m *Model) routeRows(w, h int) []string {
	if path, gone := m.missingDir(); gone {
		return normalize(MissingDirLines(path, w, h), w, h)
	}
	render := func(w, h int) []string {
		return m.withHomeSidebar(w, h, func(w, h int) []string { return m.reg.view(m.st.Route).Render(m.env(), w, h) })
	}
	if sh := m.tabStripH(h); sh > 0 {
		head := []string{TabStrip(m.tabs, m.st, w)}
		if sh == 3 {
			head = append(head, m.tabUnderline(w), "")
		}
		body := normalize(render(w, h-sh), w, h-sh)
		return append(normalize(head, w, sh), body...)
	}
	return normalize(render(w, h), w, h)
}

// normalize returns exactly h rows, each no wider than w cells.
func normalize(in []string, w, h int) []string {
	out := make([]string, h)
	for i := range out {
		if i < len(in) {
			out[i] = render.Truncate(in[i], w)
		}
	}
	return out
}

func spaces(n int) string {
	if n < 0 {
		n = 0
	}
	return strings.Repeat(" ", n)
}

func padTo(s string, w int) string { return s + spaces(w-render.Width(s)) }

func overlayDialog(rows []string, lay Layout, d dialogs.Dialog, colors *theme.Theme, light bool) {
	r := lay.Dialog
	iw, ih := r.W-4, r.H-2
	inner := d.Render(iw, ih)
	// The card covers its own cells only: the screen stays on its left and
	// right.
	put := func(y int, s string) { rows[y] = splice(rows[y], r.X, r.W, s, lay.Body.W) }
	c, ok := dialogs.ModalBG(colors, light)
	if !ok || os.Getenv("NO_COLOR") != "" {
		edge := func(s string) string { return PaintIn(colors, "primary", s) }
		put(r.Y, edge("╭"+strings.Repeat("─", r.W-2)+"╮"))
		for i := 0; i < ih; i++ {
			cell := ""
			if i < len(inner) {
				cell = render.Truncate(inner[i], iw)
			}
			put(r.Y+1+i, edge("│")+" "+padTo(cell, iw)+" "+edge("│"))
		}
		put(r.Y+r.H-1, edge("╰"+strings.Repeat("─", r.W-2)+"╯"))
		return
	}
	// A gray card: the dialog area on the modal gray, rounded off above and
	// below with half blocks of the same gray, and a thin primary bar on the
	// left that marks it as the active layer.
	bg := render.BG(c.R, c.G, c.B)
	fg := render.FG(c.R, c.G, c.B)
	bar := PaintIn(colors, "primary", "▌")
	put(r.Y, fg+strings.Repeat("▄", r.W)+render.Reset)
	for i := 0; i < ih; i++ {
		cell := ""
		if i < len(inner) {
			cell = render.Truncate(inner[i], iw)
		}
		// Every reset inside the text puts the gray back.
		cell = strings.ReplaceAll(padTo(cell, iw), render.Reset, render.Reset+bg)
		put(r.Y+1+i, bar+bg+" "+cell+"  "+render.Reset)
	}
	put(r.Y+r.H-1, fg+strings.Repeat("▀", r.W)+render.Reset)
}

// splice puts card, w cells wide, at cell x of row, keeping the row's cells
// (with their colors) on both sides; the row is total cells wide.
func splice(row string, x, w int, card string, total int) string {
	left := render.CropStyled(row, 0, x)
	left += spaces(x - render.Width(render.Plain(left)))
	right := ""
	if total > x+w {
		right = render.CropStyled(row, x+w, total)
	}
	return left + padTo(card, w) + render.Reset + right
}
func overlayToasts(rows []string, lay Layout, toasts []store.Toast) {
	t := lay.Toasts
	if t.H == 0 {
		return
	}
	if len(toasts) > t.H {
		toasts = toasts[len(toasts)-t.H:]
	}
	for i, ts := range toasts {
		v := layoutToast(ts, t.W)
		rows[t.Y+i] = spaces(t.W-render.Width(v.plain)) + v.painted
	}
}

func (m *Model) footer(w int) string {
	var parts []string
	if m.whichPreview && m.mach.IsArmed() {
		parts = append(parts, m.res.Leader().String()+" …")
	}
	if m.st.Conn != store.ConnConnected {
		parts = append(parts, "reconnecting")
	}
	return render.Truncate(strings.Join(parts, "  "), w)
}

// ---- composer: drafts and external editor ----

// composerMsg reports whether a message can change the composer text.
func composerMsg(msg any) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, RunAction, editDone, SessionOpResult, StashPushed, StashPopped:
		return true
	case ComposerMessage:
		return true
	}
	return false
}

// offer gives msg to every message view and applies what they return.
func (m *Model) offer(q *queue, msg any) {
	for _, mv := range m.reg.messageViews() {
		m.push(q, mv.Message(m.env(), msg))
	}
}

// noteComposer tells the views that the composer text changed and arms the
// draft timer.
func (m *Model) noteComposer(q *queue, before string) {
	if m.comp.Text() == before {
		return
	}
	m.draftUntil = m.now().Add(composer.DraftDelay + DraftTickInterval)
	m.offer(q, DraftEdited{})
	m.armDraft(q)
}

func (m *Model) armDraft(q *queue) {
	if m.draftArmed {
		return
	}
	m.draftArmed = true
	q.cmds = append(q.cmds, command{draft: true})
}

// DraftPending reports whether the draft timer is armed (tests and the
// headless driver use it to move the clock).
func (m *Model) DraftPending() bool { return m.draftArmed }

// ErrNoEditor is shown when EDITOR is unset and no default editor is
// installed (Requirement 5.18).
var ErrNoEditor = composer.ErrNoEditor

// openEditor starts the external editor on the composer text.
func (m *Model) openEditor(q *queue) {
	if k := m.st.Route.Kind; k != store.RouteHome && k != store.RouteSession {
		return
	}
	if strings.TrimSpace(m.getenv("EDITOR")) == "" && term.DefaultEditor(runtime.GOOS) == "" {
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not open the editor: " + ErrNoEditor.Error()), At: m.nowMS()})
		return
	}
	text := m.comp.Expand()
	q.cmds = append(q.cmds, command{edit: &text})
}

// runEdit edits text through the injected editor or the real one.
func (m *Model) runEdit(text string) editDone {
	if m.editFn != nil {
		out, err := m.editFn(text)
		return editDone{text: out, err: err}
	}
	out, err := term.EditText(m.getenv, runtime.GOOS, text, func(c *exec.Cmd) error { return c.Run() })
	return editDone{text: out, err: err}
}

func (m *Model) editCmd(text string) tea.Cmd {
	if m.editFn != nil {
		return func() tea.Msg { return m.runEdit(text) }
	}
	ex := &editExec{text: text, getenv: m.getenv}
	return tea.Exec(ex, func(err error) tea.Msg {
		if err == nil {
			err = ex.err
		}
		return editDone{text: ex.out, err: err}
	})
}

// editFinished loads the edited text, or shows the cause and keeps the input.
func (m *Model) editFinished(q *queue, d editDone) {
	if d.err != nil {
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("The editor failed: " + d.err.Error()), At: m.nowMS()})
		return
	}
	if err := composer.ApplyEdited(m.comp, d.text); err != nil {
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not load the edited text: " + err.Error()), At: m.nowMS()})
	}
}

// editExec runs the editor while Bubble Tea has released the terminal.
type editExec struct {
	text   string
	getenv func(string) string
	in     io.Reader
	out    string
	err    error
	stdout io.Writer
	stderr io.Writer
}

func (e *editExec) SetStdin(r io.Reader)  { e.in = r }
func (e *editExec) SetStdout(w io.Writer) { e.stdout = w }
func (e *editExec) SetStderr(w io.Writer) { e.stderr = w }

// Run implements tea.ExecCommand.
func (e *editExec) Run() error {
	e.out, e.err = term.EditText(e.getenv, runtime.GOOS, e.text, func(c *exec.Cmd) error {
		if e.in != nil {
			c.Stdin = e.in
		}
		if e.stdout != nil {
			c.Stdout = e.stdout
		}
		if e.stderr != nil {
			c.Stderr = e.stderr
		}
		return c.Run()
	})
	return e.err
}

// ---- agent and model cycling (Requirements 6.1, 6.2, 6.7, 6.8) ----

func (m *Model) toast(q *queue, level store.ToastLevel, text string) {
	q.msgs = append(q.msgs, store.ToastShown{Level: level, Text: text, At: m.nowMS()})
}

func selectableAgents(list []wire.AgentEntry) []wire.AgentEntry {
	var out []wire.AgentEntry
	for _, a := range list {
		if dialogs.Selectable(a) {
			out = append(out, a)
		}
	}
	return out
}

// cycleAgent makes the next (dir > 0) or previous agent the active one. The
// agent list is loaded first when the TUI has not read it yet.
func (m *Model) cycleAgent(q *queue, dir int) {
	if len(m.st.Agents) == 0 {
		m.cycleWant = dir
		q.cmds = append(q.cmds, m.effects(store.NewEffect(dialogs.EffLoadAgents))...)
		return
	}
	list := selectableAgents(m.st.Agents)
	if len(list) < 2 {
		return // Requirement 6.2: keep the active agent
	}
	next := store.CycleAgent(list, m.st.ActiveAgent, dir)
	if next == m.st.ActiveAgent {
		return
	}
	// No toast: the agent chip of the Composer shows the new agent at once,
	// and toasts of quick presses would stack up under the Composer.
	m.st.ActiveAgent = next
}

// cycleModel switches to the next (dir > 0) or previous model of the recent list.
func (m *Model) cycleModel(q *queue, dir int) {
	next, ok := store.CycleRecentModelDir(m.st.Recent, m.st.Selection.Model, dir)
	if !ok {
		m.toast(q, store.ToastInfo, "No other recent model exists.")
		return
	}
	m.selectModel(q, next)
}

// selectModel makes next the active model, keeping the effort when the model
// supports it, and shows the model name.
func (m *Model) selectModel(q *queue, next wire.ModelRef) {
	sel := store.ModelSelection{Model: next, Effort: m.st.Selection.Effort}
	name := next.ModelID
	for _, e := range m.st.Models.Models {
		if e.ProviderID == next.ProviderID && e.ModelID == next.ModelID {
			if e.Name != "" {
				name = e.Name
			}
			if fb := store.NearestEffort(e.Efforts, sel.Effort); fb.Changed {
				sel.Effort = fb.Level
				m.toast(q, store.ToastInfo, fb.Notice)
			}
		}
	}
	m.st.Selection = sel
	m.toast(q, store.ToastInfo, "Model: "+name)
}

// closeTab closes the tab of session id. Closing the active tab shows its
// neighbor as the close key does; closing another tab keeps the active one.
func (m *Model) closeTab(q *queue, id string) {
	cur := m.tabs.ActiveID()
	for i, x := range m.tabs.Items {
		if x == id {
			m.tabs.Active = i
		}
	}
	if id == cur {
		m.runAction(q, keys.ActTabClose)
		return
	}
	m.tabs.Close()
	for i, x := range m.tabs.Items {
		if x == cur {
			m.tabs.Active = i
		}
	}
}
