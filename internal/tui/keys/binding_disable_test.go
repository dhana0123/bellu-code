package keys

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseBindingDisablingFormsAreEquivalent(t *testing.T) {
	for _, v := range []any{"none", false, []any{}, []string{}, []any{"none"}, []any{false}, map[string]any{"key": "none"}} {
		got, err := ParseBinding(v)
		if err != nil {
			t.Fatalf("%#v: %v", v, err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("%#v: got %#v, want an empty non-nil list", v, got)
		}
	}
}

func TestParseBindingForms(t *testing.T) {
	cases := []struct {
		in   any
		want []string
	}{
		{"ctrl+k", []string{"ctrl+k"}},
		{[]any{"a", "none", "b"}, []string{"a", "b"}},
		{[]string{"a", "b"}, []string{"a", "b"}},
		{map[string]any{"key": "ctrl+k"}, []string{"ctrl+k"}},
		{map[string]any{"key": "ctrl+k", "event": "press"}, []string{"ctrl+k"}},
		{[]any{map[string]any{"key": "a"}, "b"}, []string{"a", "b"}},
	}
	for _, c := range cases {
		got, err := ParseBinding(c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%#v: got %#v, %v; want %#v", c.in, got, err, c.want)
		}
	}
}

func TestParseBindingReleaseIsReportedAndSkipped(t *testing.T) {
	_, err := ParseBinding(map[string]any{"key": "ctrl+k", "event": "release"})
	var re *ReleaseEventError
	if !errors.As(err, &re) || re.Key != "ctrl+k" {
		t.Fatalf("got %v", err)
	}
	got, err := ParseBinding([]any{"a", map[string]any{"key": "b", "event": "release"}})
	if !errors.As(err, &re) || !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("list: %#v, %v", got, err)
	}
}

func TestParseBindingRejectsOtherShapes(t *testing.T) {
	for _, v := range []any{nil, true, 3, "", map[string]any{}, map[string]any{"key": "a", "event": "hold"}, []any{3}} {
		if _, err := ParseBinding(v); err == nil {
			t.Errorf("%#v accepted", v)
		}
	}
}

func TestEmptyListUnbindsWithoutDiagnostic(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {}})
	if len(diags) != 0 || r.Display(ActPalette) != "" {
		t.Fatalf("palette key %q, diagnostics %v", r.Display(ActPalette), diags)
	}
}
