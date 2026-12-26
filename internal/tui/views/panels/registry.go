package panels

import (
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Factory builds the panel for a store.DialogState. A panel is a dialog that
// the app opens on top of the Session_View, so the factory has the shape of a
// dialogs.Factory.
type Factory = dialogs.Factory

var registry = struct {
	mu sync.RWMutex
	m  map[store.DialogKind]Factory
}{m: map[store.DialogKind]Factory{}}

// Register adds the factory of a panel kind. The app installs every
// registered factory on its dialog registry at construction, for kinds that
// the app does not register itself. It panics on an empty kind, a nil factory
// or a kind that is already registered. Call it from an init function.
func Register(kind store.DialogKind, f Factory) {
	if strings.TrimSpace(string(kind)) == "" || f == nil {
		panic("panels: Register: needs a kind and a factory")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, dup := registry.m[kind]; dup {
		panic("panels: Register: duplicate kind " + string(kind))
	}
	registry.m[kind] = f
}

// Registered returns the registered panel kinds in name order.
func Registered() []store.DialogKind {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	out := make([]store.DialogKind, 0, len(registry.m))
	for k := range registry.m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Lookup returns the factory registered for kind.
func Lookup(kind store.DialogKind) (Factory, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	f, ok := registry.m[kind]
	return f, ok
}
