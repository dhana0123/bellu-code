package skill

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

func skillNames() *rapid.Generator[string] {
	return rapid.StringMatching(`[a-z][a-z0-9-]{0,6}`)
}

func asSet(l []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range l {
		m[s] = true
	}
	return m
}

func sameSet(a, b []string) bool {
	x, y := asSet(a), asSet(b)
	if len(x) != len(y) {
		return false
	}
	for k := range x {
		if !y[k] {
			return false
		}
	}
	return true
}

// Feature: skills-mcp-context-composer-parity, Property 5: Enabling and disabling a skill is a round trip on the disabled set
// **Validates: Requirements 3.1, 3.2, 3.3**
func TestProperty5EnableDisableRoundTrip(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		orig := rapid.SliceOfNDistinct(skillNames(), 0, 6, func(s string) string { return s }).Draw(rt, "disabled")
		name := skillNames().Draw(rt, "name")
		res := Result{Skills: []Info{{Name: name}}}
		enabledFlag := func(set []string) bool { return Filter(res, set).Skills[0].Enabled }

		before := append([]string(nil), orig...)
		off := SetEnabled(orig, name, false)
		if enabledFlag(off) || !asSet(off)[name] {
			rt.Fatalf("disabled %q but flag/membership wrong: %v", name, off)
		}
		on := SetEnabled(off, name, true)
		if !enabledFlag(on) || asSet(on)[name] {
			rt.Fatalf("enabled %q but flag/membership wrong: %v", name, on)
		}
		// Round trip restores the original set, except the name itself,
		// which the round trip leaves enabled.
		want := asSet(orig)
		delete(want, name)
		got := asSet(on)
		if len(want) != len(got) {
			rt.Fatalf("round trip %v -> %v", orig, on)
		}
		for k := range want {
			if !got[k] {
				rt.Fatalf("lost %q: %v -> %v", k, orig, on)
			}
		}
		if !asSet(orig)[name] && !sameSet(on, orig) {
			rt.Fatalf("round trip not equal: %v vs %v", orig, on)
		}
		// Idempotence and input immutability.
		if !sameSet(SetEnabled(off, name, false), off) {
			rt.Fatalf("disable not idempotent")
		}
		a, b := append([]string(nil), orig...), before
		sort.Strings(a)
		sort.Strings(b)
		for i := range a {
			if a[i] != b[i] {
				rt.Fatalf("input modified")
			}
		}
	})
}
