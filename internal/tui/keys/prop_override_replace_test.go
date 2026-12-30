package keys

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var orPool = []string{
	"ctrl+p", "ctrl+u", "ctrl+j", "alt+b", "alt+f", "f5", "f6", "pgup", "pgdown",
	"home", "end", "ctrl+shift+c", "ctrl+g", "ctrl+t", "alt+m",
}

// orBound returns, per context, the chord texts bound to a.
func orBound(bs []Binding, a Action) map[Context][]string {
	out := map[Context][]string{}
	for _, b := range bs {
		if b.Action == a {
			out[b.Ctx] = append(out[b.Ctx], krSeqText(b)...)
		}
	}
	return out
}

// Feature: tui-reference-consistency, Property: override list replaces the default list
//
// **Validates: Requirements 2.3**
func TestPropOverrideReplacesDefaultList(t *testing.T) {
	defs := Defaults()
	base, _ := Resolve(defs, nil)
	var acts []Action
	seen := map[Action]bool{}
	for _, b := range defs {
		if b.Action != ActLeader && len(b.Seqs) > 0 && !seen[b.Action] {
			seen[b.Action] = true
			acts = append(acts, b.Action)
		}
	}
	termtest.Check(t, func(t *rapid.T) {
		a := rapid.SampledFrom(acts).Draw(t, "action")
		list := rapid.SliceOfNDistinct(rapid.SampledFrom(orPool), 1, 3, func(s string) string { return s }).Draw(t, "list")
		global := false
		for _, b := range defs {
			if b.Action == a && b.Ctx == CtxGlobal {
				global = true
			}
		}
		conflict := global && rapid.Bool().Draw(t, "conflict")
		if conflict {
			// ctrl+x belongs to the leader in the global context.
			list[rapid.IntRange(0, len(list)-1).Draw(t, "pos")] = "ctrl+x"
		}
		res, diags := Resolve(defs, map[Action][]string{a: list})
		got := orBound(res.Bindings, a)
		if conflict {
			if want := orBound(base.Bindings, a); !reflect.DeepEqual(got, want) {
				t.Fatalf("rejected override changed %s: got %v want %v", a, got, want)
			}
			named := false
			for _, d := range diags {
				if d.Action == a || d.A == a || d.B == a {
					named = true
				}
			}
			if !named {
				t.Fatalf("no diagnostic names %s: %v", a, diags)
			}
			return
		}
		for _, d := range diags {
			if d.Action == a || d.B == a {
				t.Fatalf("unexpected diagnostic for %s: %v", a, d)
			}
		}
		// Chords compare in canonical spelling (pgdown prints as pgdn).
		want := make([]string, len(list))
		for i, k := range list {
			want[i] = mustSeq(k).String()
		}
		for _, b := range defs {
			if b.Action != a {
				continue
			}
			if !reflect.DeepEqual(got[b.Ctx], want) {
				t.Fatalf("%s in %s: got %v want exactly %v (defaults %v)", a, b.Ctx, got[b.Ctx], want, krSeqText(b))
			}
		}
	})
}
