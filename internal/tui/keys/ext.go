package keys

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// ExtAction describes one action added by a group. The palette lists it under
// Title, help and the which-key panel show its resolved keys, and Defaults
// binds it to Key in Ctx.
type ExtAction struct {
	ID    Action
	Title string
	// Ctx is the context of the default binding; empty means CtxGlobal.
	Ctx Context
	// Ctxs binds the chords in several contexts (the Composer contexts, for
	// example). When set it replaces Ctx.
	Ctxs []Context
	// Key is the first default chord ("<leader>X", "ctrl+k"); empty with no
	// Keys leaves the action with an empty Chord_List, so it is reachable from
	// the Command_Palette and a user binding still applies (Requirement 3.3).
	Key string
	// Keys are the further default chords of the Chord_List after Key
	// (Requirement 2.1).
	Keys []string
	// Fallbacks are more chords of the same Chord_List, kept as a separate
	// field for the groups written before Chord_Lists existed.
	Fallbacks []string
	// Hidden keeps the action out of the palette. It stays in help and can
	// still be bound by the user.
	Hidden bool
}

type extGroup struct {
	name     string
	priority int
	actions  []ExtAction
}

var extReg = struct {
	mu     sync.RWMutex
	groups map[string]extGroup
	ids    map[Action]string // action id -> group name
}{groups: map[string]extGroup{}, ids: map[Action]string{}}

// RegisterGroup adds a named group of actions with priority 0. See
// RegisterGroupPriority.
func RegisterGroup(name string, actions []ExtAction) { RegisterGroupPriority(0, name, actions) }

// RegisterGroupPriority adds a named group of actions. Groups are ordered by
// priority, then name, and their actions follow the built-in ones in
// Registry, Defaults, Palette and Help. The order decides which of two
// conflicting bindings is "later" (see Resolve). It panics on an empty or
// duplicate group name, an empty title or id, an id that is already a built-in
// or registered action, or a default key that does not parse. Call it from an
// init function.
func RegisterGroupPriority(priority int, name string, actions []ExtAction) {
	if strings.TrimSpace(name) == "" {
		panic("keys: RegisterGroup: empty group name")
	}
	cp := append([]ExtAction(nil), actions...)
	seen := map[Action]bool{}
	for _, a := range cp {
		if a.ID == "" || a.Title == "" {
			panic(fmt.Sprintf("keys: RegisterGroup %s: action needs an id and a title", name))
		}
		if seen[a.ID] || builtinKnown(a.ID) {
			panic(fmt.Sprintf("keys: RegisterGroup %s: duplicate action %s", name, a.ID))
		}
		seen[a.ID] = true
		for _, k := range a.chords() {
			if k == "" {
				continue
			}
			if _, err := ParseSeq(k); err != nil {
				panic(fmt.Sprintf("keys: RegisterGroup %s: %s: bad key %q: %v", name, a.ID, k, err))
			}
		}
	}
	extReg.mu.Lock()
	defer extReg.mu.Unlock()
	if _, dup := extReg.groups[name]; dup {
		panic("keys: RegisterGroup: duplicate group " + name)
	}
	for _, a := range cp {
		if g, dup := extReg.ids[a.ID]; dup {
			panic(fmt.Sprintf("keys: RegisterGroup %s: action %s already in group %s", name, a.ID, g))
		}
	}
	for _, a := range cp {
		extReg.ids[a.ID] = name
	}
	extReg.groups[name] = extGroup{name: name, priority: priority, actions: cp}
}

// extActions returns the registered actions in group order.
func extActions() []ExtAction {
	extReg.mu.RLock()
	defer extReg.mu.RUnlock()
	if len(extReg.groups) == 0 {
		return nil
	}
	gs := make([]extGroup, 0, len(extReg.groups))
	for _, g := range extReg.groups {
		gs = append(gs, g)
	}
	sort.Slice(gs, func(i, j int) bool {
		if gs[i].priority != gs[j].priority {
			return gs[i].priority < gs[j].priority
		}
		return gs[i].name < gs[j].name
	})
	var out []ExtAction
	for _, g := range gs {
		out = append(out, g.actions...)
	}
	return out
}

// extInfos returns the registry entries of the registered groups.
func extInfos() []Info {
	var out []Info
	for _, a := range extActions() {
		out = append(out, Info{a.ID, a.Title})
	}
	return out
}

// extBindings returns the default bindings of the registered groups.
func extBindings() []Binding {
	var out []Binding
	for _, a := range extActions() {
		ctxs := a.Ctxs
		if len(ctxs) == 0 {
			ctx := a.Ctx
			if ctx == "" {
				ctx = CtxGlobal
			}
			ctxs = []Context{ctx}
		}
		for _, ctx := range ctxs {
			out = append(out, def(a.ID, ctx, a.chords()...))
		}
	}
	return out
}

// chords is the whole default Chord_List of a.
func (a ExtAction) chords() []string {
	var out []string
	if a.Key != "" {
		out = append(out, a.Key)
	}
	out = append(out, a.Keys...)
	return append(out, a.Fallbacks...)
}

// Hidden reports whether a is registered by a group as hidden from the palette.
func Hidden(a Action) bool {
	if hiddenDyn(a) {
		return true
	}
	for _, e := range extActions() {
		if e.ID == a {
			return e.Hidden
		}
	}
	return false
}

func builtinKnown(a Action) bool {
	for _, i := range baseRegistry() {
		if i.Action == a {
			return true
		}
	}
	return false
}
