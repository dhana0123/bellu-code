package prefs

import (
	"reflect"
	"strings"
	"testing"
)

func TestScrollAccelerationDefaultsToFalseAndOverrides(t *testing.T) {
	if Default().ScrollAcceleration() {
		t.Fatal("default is true")
	}
	p, warns := Load(map[string]any{"scroll_acceleration": true}, nil)
	if len(warns) != 0 || !p.ScrollAcceleration() {
		t.Fatalf("config: %v %v", p.ScrollAcceleration(), warns)
	}
	env := func(k string) string {
		if k == "BELLU_TUI_SCROLL_ACCELERATION" {
			return "off"
		}
		return ""
	}
	if p, _ = Load(map[string]any{"scroll_acceleration": true}, env); p.ScrollAcceleration() {
		t.Fatal("the environment does not override the file")
	}
	if _, warns = Load(map[string]any{"scroll_acceleration": "yes"}, nil); len(warns) != 1 {
		t.Fatalf("invalid value: %v", warns)
	}
}

func TestKeybindingValuesThatUnbind(t *testing.T) {
	section := map[string]any{"keybindings": map[string]any{
		"a": "none", "b": false, "c": []any{}, "d": []any{"none"}, "e": map[string]any{"key": "none"},
		"f": map[string]any{"key": "ctrl+k", "event": "press"}, "g": []any{"x", map[string]any{"key": "y"}},
	}}
	p, warns := Parse(section)
	if len(warns) != 0 {
		t.Fatal(warns)
	}
	want := map[string][]string{"a": {}, "b": {}, "c": {}, "d": {}, "e": {}, "f": {"ctrl+k"}, "g": {"x", "y"}}
	if !reflect.DeepEqual(p.Keybindings, want) {
		t.Fatalf("got %#v", p.Keybindings)
	}
	// The unbound forms survive Marshal and Parse.
	again, warns := Parse(Marshal(p))
	if len(warns) != 0 || !reflect.DeepEqual(again.Keybindings, want) {
		t.Fatalf("round trip: %#v %v", again.Keybindings, warns)
	}
}

func TestKeybindingReleaseEventIsReportedAndIgnored(t *testing.T) {
	p, warns := Parse(map[string]any{"keybindings": map[string]any{
		"a": map[string]any{"key": "ctrl+k", "event": "release"},
		"b": "ctrl+j",
	}})
	if _, bound := p.Keybindings["a"]; bound {
		t.Fatalf("release entry kept: %#v", p.Keybindings)
	}
	if !reflect.DeepEqual(p.Keybindings["b"], []string{"ctrl+j"}) {
		t.Fatalf("other entry lost: %#v", p.Keybindings)
	}
	if len(warns) != 1 || warns[0].Key != "keybindings" || !strings.Contains(warns[0].Message, "release") {
		t.Fatalf("warnings %v", warns)
	}
}

func TestKeybindingInvalidShapeIgnoresTheMapping(t *testing.T) {
	p, warns := Parse(map[string]any{"keybindings": map[string]any{"a": 3}})
	if len(p.Keybindings) != 0 || len(warns) != 1 || !strings.Contains(warns[0].Message, "ignored") {
		t.Fatalf("%#v %v", p.Keybindings, warns)
	}
}
