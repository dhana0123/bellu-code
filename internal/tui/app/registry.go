package app

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// Env is the read-mostly context handed to views and dialogs on every call.
// State is a snapshot: views never mutate it, they return messages instead.
// Composer is the one mutable object, owned by the root so that a resize or a
// route change never loses its text or cursor (Requirement 14.2).
type Env struct {
	State    store.State
	Keys     keys.Resolved
	Composer *composer.Buffer
	// Input is the same composer with its chips. Views that handle chips use
	// it; it is nil only in tests that build an Env by hand.
	Input *composer.Input
	Now   time.Time
	// LeaderPending is true while a leader sequence waits for its second key.
	// The views dim the Composer text then (Requirement 6.3).
	LeaderPending bool
}

// RouteChange is offered to the message views before the route changes, so a
// view can save the composer of the route it leaves and fill it for the route
// it enters (draft save and restore, Requirement 5.13).
type RouteChange struct{ From, To store.Route }

// DraftEdited is offered to the message views after the composer text changed.
type DraftEdited struct{}

// DraftFlush is offered to the message views when the TUI exits, so a pending
// draft is saved at once.
type DraftFlush struct{}

// ComposerMessage marks a message that can change the composer text, so the
// root checks the composer after it (draft tracking).
type ComposerMessage interface{ ComposerMessage() }

// DraftTick is offered to the message views every DraftTickInterval while a
// draft save is pending.
type DraftTick struct{}

// DraftTickInterval is the period of the draft timer. With the 1 s debounce
// of composer.Drafts a draft is saved at most 1.25 s after the last edit.
const DraftTickInterval = 250 * time.Millisecond

// RunAction asks the root to run a keyboard action as if its shortcut was
// pressed. The command palette and the help dialog send it.
type RunAction struct{ Action keys.Action }

// Outcome is what a view or dialog returns from an event. Msgs are applied in
// order; each is a store.Msg or an app message such as RunAction. Effects are
// executed after the Msgs.
type Outcome struct {
	Msgs    []any
	Effects []store.Effect
}

// View renders one route (Home, Session, or a named page). Views are plugged
// into a Registry; the root never names a concrete view.
type View interface {
	// Render returns exactly the body rows for a w x h area.
	Render(env Env, w, h int) []string
	// Key receives keys that are not shortcuts (typing, cursor movement).
	Key(env Env, k dialogs.Key) Outcome
	// Action runs a shortcut action. handled=false lets the root report it as unhandled.
	Action(env Env, a keys.Action) (out Outcome, handled bool)
}

// MouseView is implemented by views that react to the mouse. Coordinates are
// relative to the body area. Views that do not implement it ignore the mouse.
type MouseView interface {
	Mouse(env Env, m dialogs.Mouse) Outcome
}

// MessageView is implemented by views that receive app messages the store does
// not know (results of effects registered through Runner.Custom). The root
// offers each such message to every registered view that implements it.
type MessageView interface {
	Message(env Env, msg any) Outcome
}

// DialogEntry is a live dialog and what to do when it closes.
type DialogEntry struct {
	Dialog dialogs.Dialog
	// Done is called when the dialog reports Done; the root has already popped it.
	// A nil Done means closing is all that happens.
	Done func(env Env, r dialogs.Result) Outcome
}

// DialogFactory builds the live dialog for a store.DialogState that was pushed
// on the stack. A nil result makes the root drop the stack entry.
type DialogFactory func(env Env, d store.DialogState) *DialogEntry

// Registry maps routes and dialog kinds to the views that draw them. Later
// tasks register their views at construction time; the root has no knowledge of
// them.
type Registry struct {
	routes  map[store.RouteKind]View
	pages   map[string]View
	dialogs map[store.DialogKind]DialogFactory
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{
		routes:  map[store.RouteKind]View{},
		pages:   map[string]View{},
		dialogs: map[store.DialogKind]DialogFactory{},
	}
}

// Route registers the view for RouteHome or RouteSession.
func (r *Registry) Route(kind store.RouteKind, v View) { r.routes[kind] = v }

// Page registers the view for a named page of RoutePage.
func (r *Registry) Page(name string, v View) { r.pages[name] = v }

// HasPage reports whether a view is registered for the named page.
func (r *Registry) HasPage(name string) bool { _, ok := r.pages[name]; return ok }

// Dialog registers the factory for a dialog kind.
func (r *Registry) Dialog(kind store.DialogKind, f DialogFactory) { r.dialogs[kind] = f }

// view returns the view for route, or a placeholder when none is registered.
func (r *Registry) view(route store.Route) View {
	if route.Kind == store.RoutePage {
		if v, ok := r.pages[route.Page]; ok {
			return v
		}
	} else if v, ok := r.routes[route.Kind]; ok {
		return v
	}
	return placeholder{route}
}

// messageViews returns the registered views that implement MessageView.
func (r *Registry) messageViews() []MessageView {
	var out []MessageView
	for _, v := range r.routes {
		if mv, ok := v.(MessageView); ok {
			out = append(out, mv)
		}
	}
	for _, v := range r.pages {
		if mv, ok := v.(MessageView); ok {
			out = append(out, mv)
		}
	}
	return out
}

func (r *Registry) dialog(kind store.DialogKind) (DialogFactory, bool) {
	f, ok := r.dialogs[kind]
	return f, ok
}

// placeholder draws the route name until a real view is registered.
type placeholder struct{ route store.Route }

func (p placeholder) Render(_ Env, w, h int) []string {
	name := "Home"
	switch p.route.Kind {
	case store.RouteSession:
		name = "Session " + p.route.SessionID
	case store.RoutePage:
		name = "Page " + p.route.Page
	}
	rows := make([]string, h)
	if h > 0 {
		rows[h/2] = name
	}
	return rows
}
func (placeholder) Key(Env, dialogs.Key) Outcome            { return Outcome{} }
func (placeholder) Action(Env, keys.Action) (Outcome, bool) { return Outcome{}, false }

// ---- extension points ----
//
// The registries below let the parity groups add behavior from their own files
// (task group 22) without editing model.go. They are process-wide, mutex
// protected and meant to be filled from init functions. Registering the same
// name twice panics. With nothing registered every hook is a no-op.

// Handler runs a shortcut action that no built-in code handles. It runs on the
// root's update goroutine with the model, so it may read and change the app
// fields of m (tabs, title) and returns the messages and effects to apply.
type Handler func(m *Model, env Env, a keys.Action) Outcome

// MsgHandler is offered every message before the root's own switch. It returns
// handled=true to consume the message; the root then does nothing more with it.
type MsgHandler func(m *Model, env Env, msg any) (out Outcome, handled bool)

type namedMsgHandler struct {
	name     string
	priority int
	fn       MsgHandler
}

var ext = struct {
	mu       sync.RWMutex
	handlers map[keys.Action]Handler
	msgs     []namedMsgHandler // sorted by priority, then name
}{handlers: map[keys.Action]Handler{}}

// RegisterHandlers adds the handlers of actions. The root runs one after its
// own actions (exit, home, dialogs, shell) and the missing-directory check, and
// before the route view's Action. It panics on a nil handler or an action that
// already has a handler.
func RegisterHandlers(hs map[keys.Action]Handler) {
	ext.mu.Lock()
	defer ext.mu.Unlock()
	for a, h := range hs {
		if h == nil {
			panic("app: RegisterHandlers: nil handler for " + string(a))
		}
		if _, dup := ext.handlers[a]; dup {
			panic("app: RegisterHandlers: duplicate handler for " + string(a))
		}
	}
	for a, h := range hs {
		ext.handlers[a] = h
	}
}

// RegisterMsgHandler adds a message handler. Handlers run in order of priority
// (lower first), then name. It panics on an empty or duplicate name or a nil
// function.
func RegisterMsgHandler(name string, priority int, fn MsgHandler) {
	if strings.TrimSpace(name) == "" || fn == nil {
		panic("app: RegisterMsgHandler: needs a name and a function")
	}
	ext.mu.Lock()
	defer ext.mu.Unlock()
	for _, h := range ext.msgs {
		if h.name == name {
			panic("app: RegisterMsgHandler: duplicate handler " + name)
		}
	}
	ext.msgs = append(ext.msgs, namedMsgHandler{name, priority, fn})
	sort.SliceStable(ext.msgs, func(i, j int) bool {
		a, b := ext.msgs[i], ext.msgs[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.name < b.name
	})
}

// extAction runs the registered handler of a, if any, and reports whether one ran.
func (m *Model) extAction(q *queue, a keys.Action) bool {
	ext.mu.RLock()
	h := ext.handlers[a]
	ext.mu.RUnlock()
	if h == nil {
		return m.unavailableAction(q, a) // reference actions Bellu Code lacks (Requirement 21.99)
	}
	m.push(q, h(m, m.env(), a))
	return true
}

// extMessage offers msg to the registered message handlers and reports whether
// one consumed it.
func (m *Model) extMessage(q *queue, msg any) bool {
	ext.mu.RLock()
	list := ext.msgs
	ext.mu.RUnlock()
	for _, h := range list {
		if out, ok := h.fn(m, m.env(), msg); ok {
			m.push(q, out)
			return true
		}
	}
	return false
}

// installExt adds the dialogs and panels registered with dialogs.Register and
// panels.Register for kinds this registry does not know yet.
func (r *Registry) installExt() {
	add := func(kind store.DialogKind, f dialogs.Factory) {
		if _, ok := r.dialogs[kind]; ok {
			return
		}
		r.dialogs[kind] = func(env Env, d store.DialogState) *DialogEntry {
			de := dialogs.Env{State: env.State, Keys: env.Keys, Now: env.Now}
			e := f(de, d)
			if e == nil || e.Dialog == nil {
				return nil
			}
			out := &DialogEntry{Dialog: e.Dialog}
			if e.Done != nil {
				out.Done = func(env Env, res dialogs.Result) Outcome {
					fu := e.Done(dialogs.Env{State: env.State, Keys: env.Keys, Now: env.Now}, res)
					return Outcome{Msgs: fu.Msgs, Effects: fu.Effects}
				}
			}
			return out
		}
	}
	for _, k := range dialogs.Registered() {
		f, _ := dialogs.Lookup(k)
		add(k, f)
	}
	for _, k := range panels.Registered() {
		f, _ := panels.Lookup(k)
		add(k, f)
	}
}
