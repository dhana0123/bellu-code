package prefs

import (
	"reflect"
	"testing"
)

func resetExt(t *testing.T) {
	t.Helper()
	ext.mu.Lock()
	saved := ext.keys
	ext.keys = map[string]Key{}
	ext.mu.Unlock()
	t.Cleanup(func() { ext.mu.Lock(); ext.keys = saved; ext.mu.Unlock() })
}

func mustPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected a panic")
		}
	}()
	f()
}

func TestRegisterExtRoundTripAndPrecedence(t *testing.T) {
	resetExt(t)
	RegisterExt(Key{Name: "x_flag", Env: "BELLU_TUI_X_FLAG", Kind: KindBool, Default: true})
	RegisterExt(Key{Name: "x_count", Kind: KindInt, Default: 3, Min: 1, Max: 9})
	RegisterExt(Key{Name: "x_ratio", Kind: KindFloat, Default: 1.5})
	RegisterExt(Key{Name: "x_mode", Kind: KindString, Default: "a", Enum: []string{"a", "b"}})

	p, warns := Parse(nil)
	if len(warns) != 0 || !p.Bool("x_flag") || p.Int("x_count") != 3 || p.Float("x_ratio") != 1.5 || p.String("x_mode") != "a" {
		t.Fatalf("defaults wrong: %+v %v", p.Ext, warns)
	}
	p, warns = Load(map[string]any{"x_flag": false, "x_count": 99, "x_mode": "b"}, func(k string) string {
		if k == "BELLU_TUI_X_FLAG" {
			return "on"
		}
		return ""
	})
	if !p.Bool("x_flag") || p.Int("x_count") != 3 || p.String("x_mode") != "b" || len(warns) != 1 {
		t.Fatalf("precedence wrong: %+v %v", p.Ext, warns)
	}
	q, w := Parse(Marshal(p))
	if len(w) != 0 || !reflect.DeepEqual(q, p) {
		t.Fatalf("round trip differs: %+v vs %+v (%v)", q, p, w)
	}
}

func TestRegisterExtPanics(t *testing.T) {
	resetExt(t)
	RegisterExt(Key{Name: "x_a", Kind: KindBool, Default: false})
	mustPanic(t, func() { RegisterExt(Key{Name: "x_a", Kind: KindBool, Default: false}) })
	mustPanic(t, func() { RegisterExt(Key{Name: "mouse", Kind: KindBool, Default: false}) })
	mustPanic(t, func() { RegisterExt(Key{Name: "x_b", Kind: KindInt, Default: "no"}) })
	mustPanic(t, func() { RegisterExt(Key{Name: ""}) })
}

func TestNoExtKeepsDefault(t *testing.T) {
	resetExt(t)
	if Default().Ext != nil {
		t.Error("Default().Ext must be nil with no extension")
	}
	if _, ok := Marshal(Default())["x_flag"]; ok {
		t.Error("unexpected ext key")
	}
}
