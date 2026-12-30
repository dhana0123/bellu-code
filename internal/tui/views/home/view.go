package home

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// DialogProvider is the kind of the provider connection dialog the notice
// action opens. Options.ProviderDialog overrides it.
const DialogProvider store.DialogKind = "provider"

// MaxSessions is the number of recent sessions the Home_View lists.
const MaxSessions = 10

// Key chords the view adds on top of the shared actions. ctrl+o is the root's
// open-recent chord, so the view has no chord for its notices.
const chordRefresh = "ctrl+r" // reload the session list

// Options configure the view.
type Options struct {
	// Version is the TUI version string, shown on the last row.
	Version string
	// Path is the absolute path of the active project. When empty the first
	// project of the store is used.
	Path string
	// Scope selects the sessions of the current project; it should match the
	// Controller's scope.
	Scope Scope
	// ProviderDialog is the dialog kind of the provider connection dialog.
	ProviderDialog store.DialogKind
	// NoColor renders without color.
	NoColor bool
	// Rand returns a random index in [0, n) for the rotating placeholder
	// examples. Nil keeps the first example.
	Rand func(n int) int
}

// hit is a clickable cell range of the last frame. x1 == 0 means the whole row.
type hit struct {
	row    int
	kind   int
	x0, x1 int
}

// View is the Home_View. It implements app.View and app.MouseView.
type View struct {
	opts Options
	ctrl *Controller
	in   *composer.Input // used when the Env carries no shared input
	ui   *composerui.UI

	starting bool
	startErr string
	hits     []hit
	setup    setupView

	phIdx, shellIdx int // index of the placeholder examples
}

var (
	_ app.View        = (*View)(nil)
	_ app.MouseView   = (*View)(nil)
	_ app.MessageView = (*View)(nil)
)

// New creates the view.
func New(ctrl *Controller, opts Options) *View {
	if opts.ProviderDialog == "" {
		opts.ProviderDialog = DialogProvider
	}
	v := &View{opts: opts, ctrl: ctrl, in: composer.NewInput(), ui: composerui.New(composerui.OwnerHome)}
	v.rotate()
	return v
}

// Register installs the view for the home route.
func Register(reg *app.Registry, v *View) { reg.Route(store.RouteHome, v) }

// Input returns the prompt input, for the root to read or seed.
func (v *View) Input() *composer.Input { return v.in }

// input is the composer of the run, shared with the Session_View, or the
// view's own input when the Env has none.
func (v *View) input(env app.Env) *composer.Input {
	if env.Input != nil {
		return env.Input
	}
	return v.in
}

// sessionForFiles is the session whose folder the @ search reads: the newest
// of the project, "" when there is none (the search then lists agents only).
func (v *View) sessionForFiles(env app.Env) string {
	if l := v.sessions(env); len(l) > 0 {
		return l[0].ID
	}
	return ""
}

// sync applies the result of a finished start effect.
func (v *View) sync(env app.Env) {
	r := v.ctrl.take()
	if r == nil {
		return
	}
	v.starting = false
	if r.ok {
		v.startErr = ""
		if r.keep {
			return
		}
		if in := v.input(env); in.Expand() == r.text {
			in.SetText("")
		}
		return
	}
	v.startErr = r.err
}

// sessions returns the sessions to list, newest first, at most MaxSessions.
func (v *View) sessions(env app.Env) []store.SessionSummary {
	ls := v.ctrl.listState()
	var out []store.SessionSummary
	for _, s := range env.State.SessionList {
		if s.ParentID != "" {
			continue
		}
		if v.opts.Scope.any() && !ls.has(s.ID) {
			if ss := env.State.Sessions[s.ID]; ss == nil || !v.opts.Scope.match(ss.Meta) {
				continue
			}
		}
		out = append(out, s)
		if len(out) == MaxSessions {
			break
		}
	}
	return out
}

// providerMissing reports whether the Core has no usable provider.
func providerMissing(st store.State) bool {
	if st.Setup.Known {
		return !st.Setup.HasProvider
	}
	if len(st.Models.Providers) == 0 {
		return false
	}
	for _, p := range st.Models.Providers {
		if p.Usable {
			return false
		}
	}
	return true
}

func setupIncomplete(st store.State) bool { return st.Setup.Known && st.Setup.NeedsOnboard }

// runAction is the provider or setup action: it opens the provider dialog
// while no provider is connected, and otherwise the settings page.
func (v *View) runAction(env app.Env) app.Outcome {
	switch {
	case v.setup.loaded && !SetupHidden(v.setup.status) && !v.setup.status.Steps.Provider:
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: v.opts.ProviderDialog}}}}
	case v.setup.loaded && !SetupHidden(v.setup.status):
		return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: "settings"}}}}
	case providerMissing(env.State):
		return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: v.opts.ProviderDialog}}}}
	case setupIncomplete(env.State):
		return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: "settings"}}}}
	}
	return app.Outcome{}
}

func (v *View) refresh() app.Outcome {
	v.ctrl.beginLoad()
	return app.Outcome{Effects: []store.Effect{store.NewEffect(store.EffLoadSessions), store.NewEffect(app.EffSetupStatus)}}
}

func (v *View) submit(env app.Env) app.Outcome {
	v.sync(env)
	if v.starting {
		return app.Outcome{}
	}
	if act, ok := v.ui.Alias(v.input(env).Buffer.Text()); ok { // a Slash_Alias runs its palette action
		v.input(env).SetText("")
		return app.Outcome{Msgs: []any{app.RunAction{Action: act}}}
	}
	text := v.input(env).Expand()
	pending := v.input(env).PendingAttachments()
	if text == "" && len(pending) == 0 {
		return app.Outcome{}
	}
	if strings.TrimSpace(text) == "" && len(pending) == 0 {
		return app.Outcome{} // whitespace only: no session (Requirement 3.9)
	}
	v.starting, v.startErr = true, ""
	m := env.State.Selection
	kv := []string{"text", text, "agent", env.State.ActiveAgent,
		"provider_id", m.Model.ProviderID, "model_id", m.Model.ModelID, "effort", m.Effort}
	var files []wire.FileRef
	var agents []string
	for _, c := range v.input(env).Chips() {
		if c.Kind != composer.ChipMention {
			continue
		}
		if c.TargetKind == "agent" {
			agents = append(agents, c.Label)
		} else {
			files = append(files, wire.FileRef{Kind: "path", Path: c.Label, Name: c.Label})
		}
	}
	if len(files) > 0 {
		b, _ := json.Marshal(files)
		kv = append(kv, "files", string(b))
	}
	if len(agents) > 0 {
		b, _ := json.Marshal(agents)
		kv = append(kv, "agents", string(b))
	}
	if len(pending) > 0 { // uploaded after the session exists (Requirement 21.47)
		b, _ := json.Marshal(pending)
		kv = append(kv, "pending", string(b))
	}
	return app.Outcome{Effects: []store.Effect{store.NewEffect(EffStart, kv...)}}
}

// Action implements app.View.
func (v *View) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	v.sync(env)
	in := v.input(env)
	if v.ui.Open() {
		pn := map[keys.Action]string{keys.ActHistoryPrev: "up", keys.ActHistoryNext: "down", keys.ActSubmit: "enter",
			keys.ActAgentNext: "shift+tab", keys.ActAgentPrev: "shift+tab",
			keys.ActAutocompleteComplete: "tab", keys.ActAutocompletePrev: "up", keys.ActAutocompleteNext: "down"}[a]
		if pn != "" {
			if ok, effs := v.ui.Nav(in, pn, v.sessionForFiles(env)); ok {
				return app.Outcome{Effects: effs}, true
			}
		}
	}
	switch a {
	case keys.ActAutocompleteComplete, keys.ActAutocompletePrev, keys.ActAutocompleteNext:
		return app.Outcome{}, false // no suggestions shown: the root falls back (ctrl+p opens the palette)
	}
	if op := composer.OpForAction(string(a)); op != composer.OpNone {
		if op == composer.OpDeleteChar && in.Len() == 0 {
			return app.Outcome{}, false // ctrl+d on an empty Composer exits
		}
		op.Apply(in.Buffer)
		return app.Outcome{Effects: v.ui.Sync(in, v.sessionForFiles(env))}, true
	}
	if out, ok := v.ui.Action(in, v.sessionForFiles(env), "", a); ok {
		return out, true
	}
	switch a {
	case keys.ActSubmit, keys.ActComposerQueue: // nothing runs yet, so the queue key is a normal prompt
		return v.submit(env), true
	case keys.ActNewline:
		in.InsertNewline()
		return app.Outcome{Effects: v.ui.Sync(in, v.sessionForFiles(env))}, true
	case keys.ActHistoryPrev, keys.ActHistoryNext:
		up := a == keys.ActHistoryPrev
		if strings.Contains(in.Text(), "\n") {
			var moved bool
			if up {
				moved = in.Up(false)
			} else {
				moved = in.Down(false)
			}
			if moved {
				return app.Outcome{Effects: v.ui.Sync(in, v.sessionForFiles(env))}, true
			}
		}
		return app.Outcome{}, true
	}
	return app.Outcome{}, false
}

// Key implements app.View.
func (v *View) Key(env app.Env, k dialogs.Key) app.Outcome {
	v.sync(env)
	c := k.Chord
	in := v.input(env)
	sid := v.sessionForFiles(env)
	if c.Key == "" {
		if k.Text != "" { // paste
			v.startErr = ""
			return app.Outcome{Effects: v.ui.Paste(in, "", k.Text)}
		}
		return app.Outcome{}
	}
	if !c.Ctrl && !c.Alt && k.Text != "" {
		v.startErr = ""
		in.Insert(k.Text)
		if in.Buffer.Text() == "!" { // entering shell mode picks a new example
			v.rotate()
		}
		return app.Outcome{Effects: v.ui.Sync(in, sid)}
	}
	b := in
	switch {
	case k.Is(chordRefresh):
		return v.refresh()
	case k.Is("esc"):
		v.startErr = ""
		if ok, _ := v.ui.Nav(in, "esc", sid); ok {
			return app.Outcome{}
		}
	case k.Is("backspace"):
		b.DeleteBackward()
	case k.Is("delete"):
		b.DeleteForward()
	case k.Is("left"):
		b.Left(false)
	case k.Is("right"):
		b.Right(false)
	case k.Is("ctrl+left"), k.Is("alt+left"):
		b.WordLeft(false)
	case k.Is("ctrl+right"), k.Is("alt+right"):
		b.WordRight(false)
	case k.Is("home"), k.Is("ctrl+a"):
		b.LineStart(false)
	case k.Is("end"), k.Is("ctrl+e"):
		b.LineEnd(false)
	case k.Is("ctrl+k"):
		b.KillToLineEnd()
	case k.Is("ctrl+u"), k.Is("alt+u"):
		b.KillToLineStart()
	case k.Is("ctrl+w"):
		b.KillWordBackward()
	case k.Is("alt+y"): // ctrl+y is redo (keys.ActComposerRedo)
		b.Yank()
	case k.Is("ctrl+z"):
		b.Undo()
	}
	return app.Outcome{Effects: v.ui.Sync(in, sid)}
}

// Message implements app.MessageView: the result of the start effect and of
// the Composer popups and uploads.
func (v *View) Message(env app.Env, msg any) app.Outcome {
	if out, ok := v.setupMessage(msg); ok {
		return out
	}
	switch msg.(type) {
	case Started:
		v.sync(env)
		return app.Outcome{}
	}
	if composerui.Handles(msg) {
		return app.Outcome{Msgs: v.ui.Message(msg, v.input(env), "", env.Now.UnixMilli())}
	}
	return app.Outcome{}
}

// Mouse implements app.MouseView. A click on the update notice opens the
// update dialog (or exits once the update is installed), a click on the footer
// MCP count opens the MCP list, a click on the onboarding hint runs its
// action. A click elsewhere, including the prompt, does nothing: the prompt is
// always focused.
func (v *View) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
	v.sync(env)
	if m.Wheel != 0 || m.Release {
		return app.Outcome{}
	}
	for _, h := range v.hits {
		if h.row != m.Y || (h.x1 != 0 && (m.X < h.x0 || m.X >= h.x1)) {
			continue
		}
		switch h.kind {
		case hitOnboard:
			return v.runAction(env)
		case hitMCP:
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActMCPList}}}
		case hitAgent:
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActAgentList}}}
		case hitModel:
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActModelList}}}
		case hitAttach:
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActPalette}}}
		case hitIntel:
			return app.Outcome{Msgs: []any{app.RunAction{Action: app.ActIntelConnect}}}
		case hitOwnGraph:
			return app.Outcome{Msgs: []any{app.OpenSettingsPage{ID: "knowledge-graph"}}}
		case hitUpdate:
			if u := env.State.Update; u != nil && u.Installed {
				return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActExit}}}
			}
			return app.Outcome{Msgs: []any{app.RunAction{Action: keys.ActUpdate}}}
		}
	}
	return app.Outcome{}
}
