package provider

import (
	"fmt"
	"sort"
	"sync"
)

// Registry holds providers keyed by provider id.
type Registry struct {
	mu       sync.RWMutex
	m        map[string]Provider
	fallback Fallback
}

// Fallback returns a provider for an id that is not registered.
type Fallback func(id string) (Provider, bool)

// SetFallback installs a factory that Get consults when no provider is
// registered under id. Registered providers always win.
func (r *Registry) SetFallback(f Fallback) {
	r.mu.Lock()
	r.fallback = f
	r.mu.Unlock()
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{m: map[string]Provider{}} }

// Register adds p under p.ID(). It fails on an empty or duplicate id.
func (r *Registry) Register(p Provider) error {
	if p == nil || p.ID() == "" {
		return fmt.Errorf("provider: empty id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.m[p.ID()]; dup {
		return fmt.Errorf("provider: duplicate id %q", p.ID())
	}
	r.m[p.ID()] = p
	return nil
}

// Get returns the provider with the given id.
func (r *Registry) Get(id string) (Provider, bool) {
	r.mu.RLock()
	p, ok := r.m[id]
	f := r.fallback
	r.mu.RUnlock()
	if ok || f == nil {
		return p, ok
	}
	return f(id)
}

// IDs returns the registered ids in sorted order.
func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.m))
	for id := range r.m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Available returns the ids of registered providers that can be used now: those
// that need no credentials, and those for which has(id) reports stored
// credentials. The result is sorted.
func (r *Registry) Available(has func(id string) bool) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var ids []string
	for id, p := range r.m {
		if !p.NeedsCredentials() || (has != nil && has(id)) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
