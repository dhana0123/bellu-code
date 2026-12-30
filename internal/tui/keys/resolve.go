package keys

import (
	"fmt"
	"sort"
)

// DiagKind classifies a diagnostic.
type DiagKind string

const (
	Invalid  DiagKind = "invalid"
	Conflict DiagKind = "conflict"
)

// Diagnostic reports a configuration problem. For Invalid, Action is the
// configured action name and Key the offending text. For Conflict, A is the
// earlier action, B the later one, and Key the shared key.
type Diagnostic struct {
	Kind    DiagKind
	Action  Action
	A, B    Action
	Key     string
	Context Context
	Message string
	// UserBinding is set on a Conflict where the user binding of A keeps the
	// chord and the default of B loses it (Requirement 3.9).
	UserBinding bool
}

func (d Diagnostic) String() string { return d.Message }

// Resolved is the effective binding set after applying user overrides.
type Resolved struct {
	Bindings []Binding
}

// Lookup returns the action bound to seq in ctx. A binding in the global
// context matches in every context; a specific context wins over global.
func (r Resolved) Lookup(ctx Context, seq KeySeq) (Action, bool) {
	var global Action
	var found bool
	for _, b := range r.Bindings {
		for _, s := range b.Seqs {
			if !s.Equal(seq) {
				continue
			}
			if b.Ctx == ctx {
				return b.Action, true
			}
			if b.Ctx == CtxGlobal && !found {
				global, found = b.Action, true
			}
		}
	}
	return global, found
}

// Keys returns the text of the keys bound to a, in Chord_List order, for the
// palette and help. A chord that the action holds in several contexts is
// listed once.
func (r Resolved) Keys(a Action) []string {
	var out []string
	seen := map[string]bool{}
	for _, b := range r.Bindings {
		if b.Action == a {
			for _, s := range b.Seqs {
				if k := s.String(); !seen[k] {
					seen[k] = true
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// Display returns the primary key of a, or "" when it has none.
func (r Resolved) Display(a Action) string {
	if k := r.Keys(a); len(k) > 0 {
		return k[0]
	}
	return ""
}

// Leader returns the leader chord.
func (r Resolved) Leader() Chord {
	for _, b := range r.Bindings {
		if b.Action == ActLeader && len(b.Seqs) > 0 {
			return b.Seqs[0].Chord
		}
	}
	return mustSeq("ctrl+x").Chord
}

type claim struct {
	binding int
	action  Action
}

// Resolve applies user overrides (action -> key strings) to defaults.
//
// An override replaces the whole Chord_List of the action: every default chord
// that the override does not repeat is unbound for that action, and the lists
// never merge (Requirement 2.3). Unknown actions and unparseable strings are
// reported and ignored, so the default stays. An empty list unbinds the action.
//
// Conflicts, in the same context:
//   - Two overrides on one chord: the earlier action keeps the chord, and the
//     later action keeps its default list.
//   - An override and the default of another action: the override keeps the
//     chord, the default of the other action loses it, and the conflict is
//     reported (Requirement 3.9).
//   - Two defaults on one chord: the later action keeps it (Requirement 2.5).
func Resolve(defaults []Binding, user map[Action][]string) (Resolved, []Diagnostic) {
	var diags []Diagnostic
	user = resolveAliases(user)
	overrides := map[Action][]KeySeq{}
	names := make([]string, 0, len(user))
	for a := range user {
		names = append(names, string(a))
	}
	sort.Strings(names)
	for _, n := range names {
		a := Action(n)
		if !Known(a) {
			diags = append(diags, Diagnostic{Kind: Invalid, Action: a,
				Message: fmt.Sprintf("keybinding for unknown action %q ignored", n)})
			continue
		}
		seqs := []KeySeq{}
		ok := true
		for _, s := range user[a] {
			q, err := ParseSeq(s)
			if err == nil && a == ActLeader && q.Leader {
				err = fmt.Errorf("the leader key cannot itself use the leader")
			}
			if err != nil {
				diags = append(diags, Diagnostic{Kind: Invalid, Action: a, Key: s,
					Message: fmt.Sprintf("invalid keybinding %q for %s: %v; keeping default", s, n, err)})
				ok = false
				break
			}
			seqs = append(seqs, q)
		}
		if ok {
			overrides[a] = seqs
		}
	}
	out := make([]Binding, len(defaults))
	for i, b := range defaults {
		b.Seqs = append([]KeySeq(nil), b.Seqs...)
		out[i] = b
	}
	key := func(ctx Context, s KeySeq) string { return string(ctx) + "|" + s.String() }

	// Pass 1: overrides, in registry order.
	userOwner := map[string]claim{}
	applied := make([]bool, len(out))
	// The default leader chord stays with the leader unless the user rebinds
	// the leader: another action's override cannot take it, because the leader
	// prefix would shadow that action anyway.
	if _, ok := overrides[ActLeader]; !ok {
		for i, b := range out {
			if b.Action == ActLeader {
				for _, s := range b.Seqs {
					userOwner[key(b.Ctx, s)] = claim{binding: i, action: ActLeader}
				}
			}
		}
	}
	// An override applies in every context where the action has defaults, or in
	// none: a conflict or a disallowed chord in one context rejects it in all,
	// so the action never carries the override in one context and the default
	// in another (Requirement 2.3).
	decided := map[Action]bool{}
	for i := range out {
		act := out[i].Action
		seqs, ok := overrides[act]
		if !ok || decided[act] {
			continue
		}
		decided[act] = true
		var idx []int
		for j := i; j < len(out); j++ {
			if out[j].Action == act {
				idx = append(idx, j)
			}
		}
		rejected := false
		for _, j := range idx {
			ctx := out[j].Ctx
			if s, allowed := seqAllowed(ctx, seqs); !allowed {
				diags = append(diags, Diagnostic{Kind: Invalid, Action: act, Key: s.String(), Context: ctx,
					Message: seqNotAllowedMsg(act, ctx, s)})
				rejected = true
				break
			}
			if cl, k, bad := firstConflict(userOwner, ctx, seqs, key); bad && cl.action != act {
				diags = append(diags, conflictDiag(cl.action, act, k, ctx))
				rejected = true
				break
			}
		}
		if rejected {
			continue
		}
		for _, j := range idx {
			out[j].Seqs = append([]KeySeq(nil), seqs...)
			applied[j] = true
			for _, s := range seqs {
				userOwner[key(out[j].Ctx, s)] = claim{binding: j, action: act}
			}
		}
	}

	// Pass 2: defaults.
	owner := map[string]claim{}
	for k, c := range userOwner {
		owner[k] = c
	}
	for i := range out {
		b := &out[i]
		if applied[i] {
			continue
		}
		kept := b.Seqs[:0:0]
		for _, s := range b.Seqs {
			k := key(b.Ctx, s)
			c, taken := owner[k]
			switch {
			case !taken || c.action == b.Action:
				kept = append(kept, s)
				owner[k] = claim{binding: i, action: b.Action}
			case applied[c.binding]:
				// The user binding of another action holds the chord.
				diags = append(diags, userConflictDiag(c.action, b.Action, s.String(), b.Ctx))
			default:
				// An earlier default holds it: the later action keeps its default.
				diags = append(diags, conflictDiag(c.action, b.Action, s.String(), b.Ctx))
				prev := &out[c.binding]
				prev.Seqs = removeSeq(prev.Seqs, s)
				kept = append(kept, s)
				owner[k] = claim{binding: i, action: b.Action}
			}
		}
		b.Seqs = kept
	}
	out = unavailableBindings(out, overrides, owner, &diags)
	diags = append(diags, seqConflicts(out)...)
	return Resolved{Bindings: out}, diags
}

func firstConflict(owner map[string]claim, ctx Context, seqs []KeySeq, key func(Context, KeySeq) string) (claim, string, bool) {
	for _, s := range seqs {
		if c, ok := owner[key(ctx, s)]; ok {
			return c, s.String(), true
		}
	}
	return claim{}, "", false
}

func conflictDiag(a, b Action, k string, ctx Context) Diagnostic {
	return Diagnostic{Kind: Conflict, A: a, B: b, Key: k, Context: ctx,
		Message: fmt.Sprintf("keybinding conflict: %s and %s both use %s in %s; %s keeps its default", a, b, k, ctx, b)}
}

// userConflictDiag reports a default chord of b that a user binding of a holds.
func userConflictDiag(a, b Action, k string, ctx Context) Diagnostic {
	return Diagnostic{Kind: Conflict, A: a, B: b, Key: k, Context: ctx, UserBinding: true,
		Message: fmt.Sprintf("keybinding conflict: your binding for %s and the default of %s both use %s in %s; %s keeps it and %s is unbound until one of them changes", a, b, k, ctx, a, b)}
}

func removeSeq(seqs []KeySeq, s KeySeq) []KeySeq {
	out := seqs[:0:0]
	for _, q := range seqs {
		if !q.Equal(s) {
			out = append(out, q)
		}
	}
	return out
}

// LookupExact finds the action bound to seq in exactly ctx, ignoring global bindings.
func (r Resolved) LookupExact(ctx Context, seq KeySeq) (Action, bool) {
	for _, b := range r.Bindings {
		if b.Ctx != ctx {
			continue
		}
		for _, s := range b.Seqs {
			if s.Equal(seq) {
				return b.Action, true
			}
		}
	}
	return "", false
}

// seqConflicts reports, as the startup conflict report of 12.5 does, every
// binding that is a prefix of a longer Key_Sequence of another action in the
// same context. The single chord of such a binding never runs, because the
// longer sequence holds it (Requirement 22.58). Both bindings stay.
func seqConflicts(bs []Binding) []Diagnostic {
	var diags []Diagnostic
	type pair struct {
		ctx  Context
		a, b string
	}
	seen := map[pair]bool{}
	for i, x := range bs {
		for _, xs := range x.Seqs {
			if xs.Leader {
				continue
			}
			xc := xs.Chords()
			for j, y := range bs {
				if i == j || x.Ctx != y.Ctx || x.Action == y.Action {
					continue
				}
				for _, ys := range y.Seqs {
					if ys.Leader || !chordsPrefix(ys.Chords(), xc) {
						continue
					}
					p := pair{x.Ctx, xs.String(), ys.String()}
					if seen[p] {
						continue
					}
					seen[p] = true
					diags = append(diags, Diagnostic{Kind: Conflict, A: y.Action, B: x.Action, Key: xs.String(), Context: x.Ctx,
						Message: fmt.Sprintf("keybinding conflict: %s of %s is the start of the sequence %s of %s in %s; %s never runs",
							xs.String(), x.Action, ys.String(), y.Action, x.Ctx, x.Action)})
				}
			}
		}
	}
	return diags
}
