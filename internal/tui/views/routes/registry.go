package routes

import (
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/app"
)

// Factory builds the view of a Route_Screen. It runs once, from Install.
type Factory func() app.View

var registry = struct {
	mu sync.RWMutex
	m  map[string]Factory
}{m: map[string]Factory{}}

// Register adds the screen with page id. It panics on an empty id, a nil
// factory or an id that is already registered. Call it from an init function.
func Register(id string, f Factory) {
	if strings.TrimSpace(id) == "" || f == nil {
		panic("routes: Register: needs an id and a factory")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, dup := registry.m[id]; dup {
		panic("routes: Register: duplicate screen " + id)
	}
	registry.m[id] = f
}

// IDs returns the registered page ids in name order.
func IDs() []string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	out := make([]string, 0, len(registry.m))
	for id := range registry.m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Install registers every screen as a page of reg, in id order. A page id that
// reg already has keeps its view. The TUI wiring calls it once, next to
// pages.Register.
func Install(reg *app.Registry) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	for _, id := range sortedIDs(registry.m) {
		if reg.HasPage(id) {
			continue
		}
		reg.Page(id, registry.m[id]())
	}
}

func sortedIDs(m map[string]Factory) []string {
	out := make([]string, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
