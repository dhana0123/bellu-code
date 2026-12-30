package app

import (
	"context"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// EffectFunc runs an effect of a kind that the store and the Runner do not
// define. It runs off the update goroutine, like the handlers of Runner.Custom,
// and returns the messages to apply. r gives access to the Runner fields (API,
// Now); an API call beyond the API interface asserts r.API to the interface it
// needs.
type EffectFunc func(ctx context.Context, r *Runner, e store.Effect) []any

var effectExt = struct {
	mu sync.RWMutex
	m  map[store.EffectKind]EffectFunc
}{m: map[store.EffectKind]EffectFunc{}}

// RegisterEffect adds the handler of an effect kind. The Runner consults it
// after Runner.Custom, so a kind in Custom wins. It panics on an empty kind, a
// nil function or a kind that is already registered. Call it from an init
// function.
func RegisterEffect(kind store.EffectKind, fn EffectFunc) {
	if strings.TrimSpace(string(kind)) == "" || fn == nil {
		panic("app: RegisterEffect: needs a kind and a function")
	}
	effectExt.mu.Lock()
	defer effectExt.mu.Unlock()
	if _, dup := effectExt.m[kind]; dup {
		panic("app: RegisterEffect: duplicate kind " + string(kind))
	}
	effectExt.m[kind] = fn
}

func lookupEffect(kind store.EffectKind) (EffectFunc, bool) {
	effectExt.mu.RLock()
	defer effectExt.mu.RUnlock()
	f, ok := effectExt.m[kind]
	return f, ok
}
