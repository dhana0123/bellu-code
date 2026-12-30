package dialogs

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Env is what a registered factory receives: a snapshot of the UI state, the
// resolved keys and the current time. Factories must not modify State.
type Env struct {
	State store.State
	Keys  keys.Resolved
	Now   time.Time
}

// Followup is what a dialog asks for after it closes: messages for the root
// (store messages or app messages) and effects, applied in that order.
type Followup struct {
	Msgs    []any
	Effects []store.Effect
}

// Entry is a live dialog built by a Factory. Done runs after the root popped
// the dialog; a nil Done means closing is all that happens.
type Entry struct {
	Dialog Dialog
	Done   func(env Env, r Result) Followup
}

// Factory builds the dialog for a store.DialogState that was pushed on the
// stack. A nil result makes the root drop the stack entry.
type Factory func(env Env, d store.DialogState) *Entry

var factories = struct {
	mu sync.RWMutex
	m  map[store.DialogKind]Factory
}{m: map[store.DialogKind]Factory{}}

// Register adds the factory of a dialog kind. The app installs every
// registered factory on its dialog registry at construction, for kinds that
// the app does not register itself. It panics on an empty kind, a nil factory
// or a kind that is already registered. Call it from an init function.
func Register(kind store.DialogKind, f Factory) {
	if strings.TrimSpace(string(kind)) == "" || f == nil {
		panic("dialogs: Register: needs a kind and a factory")
	}
	factories.mu.Lock()
	defer factories.mu.Unlock()
	if _, dup := factories.m[kind]; dup {
		panic("dialogs: Register: duplicate kind " + string(kind))
	}
	factories.m[kind] = f
}

// Registered returns the registered kinds in name order.
func Registered() []store.DialogKind {
	factories.mu.RLock()
	defer factories.mu.RUnlock()
	out := make([]store.DialogKind, 0, len(factories.m))
	for k := range factories.m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Lookup returns the factory registered for kind.
func Lookup(kind store.DialogKind) (Factory, bool) {
	factories.mu.RLock()
	defer factories.mu.RUnlock()
	f, ok := factories.m[kind]
	return f, ok
}
