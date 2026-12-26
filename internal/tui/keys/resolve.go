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

// Keys returns the text of the keys bound to a, primary first, for the
// palette and help.
func (r Resolved) Keys(a Action) []string {
	var out []string
	for _, b := range r.Bindings {
		if b.Action == a {
			for _, s := range b.Seqs {
				out = append(out, s.String())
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
// An override replaces the action's primary binding. Unknown actions and
// unparseable strings are reported and ignored, so the default stays. When a
// binding would share a key with an earlier action in the same context, the
// conflict is reported and the later action keeps its default. An empty list
// unbinds the action.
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
	owner := map[string]claim{}
	key := func(ctx Context, s KeySeq) string { return string(ctx) + "|" + s.String() }

	for i := range out {
		b := &out[i]
		if seqs, ok := overrides[b.Action]; ok && !b.Fallback {
			if s, allowed := seqAllowed(b.Ctx, seqs); !allowed {
				diags = append(diags, Diagnostic{Kind: Invalid, Action: b.Action, Key: s.String(), Context: b.Ctx,
					Message: seqNotAllowedMsg(b.Action, b.Ctx, s)})
			} else if c, k, bad := firstConflict(owner, b.Ctx, seqs, key); bad {
				diags = append(diags, conflictDiag(c.action, b.Action, k, b.Ctx))
			} else {
				b.Seqs = seqs
			}
		}
		for _, s := range b.Seqs {
			k := key(b.Ctx, s)
			if c, taken := owner[k]; taken && c.action != b.Action {
				// A default collides with an earlier override: report it, the
				// later action keeps its default and the earlier loses that key.
				diags = append(diags, conflictDiag(c.action, b.Action, s.String(), b.Ctx))
				prev := &out[c.binding]
				prev.Seqs = removeSeq(prev.Seqs, s)
			}
			owner[k] = claim{binding: i, action: b.Action}
		}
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
