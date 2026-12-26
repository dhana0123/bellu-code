package store

import (
	"sort"
	"strings"
	"sync"
)

// ReducerFunc is an extension reducer. It receives the state after the base
// reducer and the same message, and returns the next state and extra effects.
// Like Reduce it must be pure: copy any map or slice it changes.
type ReducerFunc func(s State, m Msg) (State, []Effect)

type extReducer struct {
	name     string
	priority int
	fn       ReducerFunc
}

var reducers = struct {
	mu   sync.RWMutex
	list []extReducer // sorted by priority, then name
}{}

// RegisterReducer adds an extension reducer with priority 0. See
// RegisterReducerPriority.
func RegisterReducer(name string, fn ReducerFunc) { RegisterReducerPriority(0, name, fn) }

// RegisterReducerPriority adds an extension reducer that Reduce runs after the
// base reducer, in order of priority and then name. It panics on an empty or
// duplicate name or a nil function. Call it from an init function.
func RegisterReducerPriority(priority int, name string, fn ReducerFunc) {
	if strings.TrimSpace(name) == "" || fn == nil {
		panic("store: RegisterReducer: needs a name and a function")
	}
	reducers.mu.Lock()
	defer reducers.mu.Unlock()
	for _, r := range reducers.list {
		if r.name == name {
			panic("store: RegisterReducer: duplicate reducer " + name)
		}
	}
	reducers.list = append(reducers.list, extReducer{name, priority, fn})
	sort.SliceStable(reducers.list, func(i, j int) bool {
		a, b := reducers.list[i], reducers.list[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.name < b.name
	})
}

// reduceExt runs the extension reducers on the result of the base reducer and
// appends their effects to effs.
func reduceExt(s State, m Msg, effs []Effect) (State, []Effect) {
	reducers.mu.RLock()
	list := reducers.list
	reducers.mu.RUnlock()
	for _, r := range list {
		var more []Effect
		s, more = r.fn(s, m)
		effs = append(effs, more...)
	}
	return s, effs
}
