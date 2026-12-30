package keys

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var krValidKeys = []string{
	"ctrl+x", "ctrl+p", "enter", "tab", "esc", "pgup", "f5", "alt+b", "ctrl+j", "ctrl+u",
	"<leader>n", "<leader>h", "<leader>y", "<leader>q", "ctrl+shift+c", "up", "end",
}

var krInvalidKeys = []string{"", "ctrl+", "hyper+x", "ctrl+ctrl+x", "f13", "<leader>", "foo", "ctrl+alt+"}

// krOverrideMap draws a user override map mixing valid keys, invalid strings,
// unknown actions and deliberate key collisions.
func krOverrideMap(t *rapid.T) map[Action][]string {
	reg := Registry()
	n := rapid.IntRange(0, 8).Draw(t, "n")
	m := map[Action][]string{}
	for i := 0; i < n; i++ {
		var a Action
		if rapid.IntRange(0, 5).Draw(t, "unk") == 0 {
			a = Action("unknown.action." + rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "uname"))
		} else {
			a = reg[rapid.IntRange(0, len(reg)-1).Draw(t, "ai")].Action
		}
		var k string
		if rapid.IntRange(0, 3).Draw(t, "bad") == 0 {
			k = rapid.SampledFrom(krInvalidKeys).Draw(t, "badkey")
		} else {
			k = rapid.SampledFrom(krValidKeys).Draw(t, "key")
		}
		m[a] = []string{k}
	}
	return m
}

// krValid reports whether Resolve should accept key for action a.
func krValid(a Action, key string) (KeySeq, bool) {
	q, err := ParseSeq(key)
	if err != nil || (a == ActLeader && q.Leader) {
		return KeySeq{}, false
	}
	return q, true
}

func krPrimary(b []Binding, a Action) (Binding, Context, bool) {
	for _, x := range b {
		if x.Action == a {
			return x, x.Ctx, true
		}
	}
	return Binding{}, "", false
}

func krSeqText(b Binding) []string {
	var out []string
	for _, s := range b.Seqs {
		out = append(out, s.String())
	}
	return out
}

// Feature: bellu-code-tui, Property 37: Keybinding resolution
//
// **Validates: Requirements 12.2, 12.3, 12.4, 12.5, 12.6**
func TestProp37KeybindingResolution(t *testing.T) {
	defs := Defaults()

	// Defaults: every action has a binding (its Chord_List may be empty, see
	// Requirement 2.7), no diagnostics, leader is ctrl+x.
	base, bdiags := Resolve(defs, nil)
	if len(bdiags) != 0 {
		t.Fatalf("defaults produce diagnostics: %v", bdiags)
	}
	if got := base.Leader().String(); got != "ctrl+x" {
		t.Fatalf("default leader = %q, want ctrl+x", got)
	}
	count := map[Action]int{}
	for _, b := range defs {
		count[b.Action]++
	}
	for _, info := range Registry() {
		if count[info.Action] < 1 {
			t.Fatalf("%s has no default binding", info.Action)
		}
	}

	termtest.Check(t, func(t *rapid.T) {
		user := krOverrideMap(t)
		res, diags := Resolve(Defaults(), user)

		invalidDiag := map[Action]int{}
		inConflictA := map[Action]bool{}
		inConflictB := map[Action]bool{}
		for _, d := range diags {
			switch d.Kind {
			case Invalid:
				invalidDiag[d.Action]++
			case Conflict:
				if d.A == d.B || d.Key == "" {
					t.Fatalf("malformed conflict %+v", d)
				}
				for _, part := range []string{string(d.A), string(d.B), d.Key} {
					if !strings.Contains(d.Message, part) {
						t.Fatalf("conflict message %q lacks %q", d.Message, part)
					}
				}
				inConflictA[d.A] = true
				inConflictB[d.B] = true
			default:
				t.Fatalf("unknown diagnostic kind %q", d.Kind)
			}
		}

		for a, keys := range user {
			_, valid := krValid(a, keys[0])
			wantInvalid := !Known(a) || !valid
			if wantInvalid != (invalidDiag[a] == 1) || invalidDiag[a] > 1 {
				t.Fatalf("action %q key %q: invalid diags = %d, want invalid=%v", a, keys[0], invalidDiag[a], wantInvalid)
			}
			if !Known(a) {
				continue
			}
			def, _, _ := krPrimary(Defaults(), a)
			got, _, _ := krPrimary(res.Bindings, a)
			if wantInvalid && !inConflictA[a] && !inConflictB[a] {
				// Default kept.
				if strings.Join(krSeqText(got), ",") != strings.Join(krSeqText(def), ",") {
					t.Fatalf("%s: invalid override changed binding %v -> %v", a, krSeqText(def), krSeqText(got))
				}
			}
			if !wantInvalid && !inConflictA[a] && !inConflictB[a] {
				// Applied, and Display/Keys/Help reflect it.
				q, _ := krValid(a, keys[0])
				if res.Display(a) != q.String() || res.Keys(a)[0] != q.String() {
					t.Fatalf("%s: display %q, want %q", a, res.Display(a), q.String())
				}
			}
		}
		// Every invalid diagnostic corresponds to a configured entry.
		for a := range invalidDiag {
			if _, ok := user[a]; !ok {
				t.Fatalf("invalid diagnostic for unconfigured action %q", a)
			}
		}

		// In a conflict the later action keeps its default and the
		// contested key is never shared.
		for _, d := range diags {
			if d.Kind != Conflict {
				continue
			}
			holds := func(a Action) bool {
				for _, b := range res.Bindings {
					if b.Action != a || b.Ctx != d.Context {
						continue
					}
					for _, s := range b.Seqs {
						if s.String() == d.Key {
							return true
						}
					}
				}
				return false
			}
			if holds(d.A) && holds(d.B) {
				t.Fatalf("conflict %s/%s on %s: both still hold the key", d.A, d.B, d.Key)
			}
			if d.UserBinding {
				// A user binding keeps the chord; the default of B lost it.
				if !holds(d.A) || holds(d.B) {
					t.Fatalf("user conflict %s/%s on %s: A holds %v, B holds %v", d.A, d.B, d.Key, holds(d.A), holds(d.B))
				}
			} else if !holds(d.B) && !inConflictA[d.B] {
				// The later action's contested override was rejected: it
				// carries only chords of its default list.
				def, _, _ := krPrimary(Defaults(), d.B)
				got, _, _ := krPrimary(res.Bindings, d.B)
				in := map[string]bool{}
				for _, k := range krSeqText(def) {
					in[k] = true
				}
				for _, k := range krSeqText(got) {
					if !in[k] {
						t.Fatalf("later action %s carries %s, not in its default %v", d.B, k, krSeqText(def))
					}
				}
			}
		}

		// No two actions share a key in one context.
		owner := map[string]Action{}
		for _, b := range res.Bindings {
			for _, s := range b.Seqs {
				k := string(b.Ctx) + "|" + s.String()
				if prev, ok := owner[k]; ok && prev != b.Action {
					t.Fatalf("%s and %s share %s", prev, b.Action, k)
				}
				owner[k] = b.Action
			}
		}

		// Leader chord: default ctrl+x unless validly overridden without conflict.
		want := "ctrl+x"
		if keys, ok := user[ActLeader]; ok {
			if q, valid := krValid(ActLeader, keys[0]); valid && !inConflictA[ActLeader] && !inConflictB[ActLeader] {
				want = q.Chord.String()
			}
		}
		if !inConflictA[ActLeader] && !inConflictB[ActLeader] && res.Leader().String() != want {
			t.Fatalf("leader = %q, want %q", res.Leader().String(), want)
		}
	})
}
