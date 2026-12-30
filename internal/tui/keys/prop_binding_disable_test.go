package keys

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 77: Disabling binding forms are equivalent
// **Validates: Requirements 21.96, 21.97**
func TestPropDisablingBindingFormsAreEquivalent(t *testing.T) {
	reg := Registry()
	termtest.Check(t, func(t *rapid.T) {
		a := reg[rapid.IntRange(0, len(reg)-1).Draw(t, "action")].Action

		// The action having no key: an empty override list.
		none, noneDiags := Resolve(Defaults(), map[Action][]string{a: {}})

		forms := []any{"none", false, []any{}, []string{}}
		form := rapid.SampledFrom(forms).Draw(t, "form")
		seqs, err := ParseBinding(form)
		if err != nil {
			t.Fatalf("%#v: %v", form, err)
		}
		got, diags := Resolve(Defaults(), map[Action][]string{a: seqs})
		if !reflect.DeepEqual(got, none) || !reflect.DeepEqual(diags, noneDiags) {
			t.Fatalf("form %#v resolves differently from an action with no key", form)
		}

		// The object form with event press resolves like the plain string.
		key := rapid.OneOf(
			rapid.SampledFrom(krValidKeys),
			rapid.SampledFrom(krInvalidKeys),
			rapid.SampledFrom([]string{"none", "  ", " ctrl+x "}),
			rapid.String(),
		).Draw(t, "key")
		plain, plainErr := ParseBinding(key)
		for _, obj := range []map[string]any{
			{"key": key, "event": "press"},
			{"key": key},
		} {
			o, oErr := ParseBinding(obj)
			if (plainErr == nil) != (oErr == nil) || !reflect.DeepEqual(plain, o) {
				t.Fatalf("key %q: plain %#v/%v, object %#v/%v", key, plain, plainErr, o, oErr)
			}
			if plainErr != nil {
				continue
			}
			want, wantDiags := Resolve(Defaults(), map[Action][]string{a: plain})
			have, haveDiags := Resolve(Defaults(), map[Action][]string{a: o})
			if !reflect.DeepEqual(want, have) || !reflect.DeepEqual(wantDiags, haveDiags) {
				t.Fatalf("key %q: object form resolves differently", key)
			}
		}
	})
}
