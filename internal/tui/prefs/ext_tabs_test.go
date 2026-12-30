package prefs

import "testing"

// Requirement 8.4: the tab layout accepts horizontal and vertical, and reads the
// old values top and bottom as horizontal and side as vertical.
func TestTabsPositionAliases(t *testing.T) {
	var key Key
	for _, k := range ExtKeys() {
		if k.Name == KeyTabsPosition {
			key = k
		}
	}
	for in, want := range map[string]string{
		"horizontal": TabsHorizontal, "vertical": TabsVertical,
		"top": TabsHorizontal, "bottom": TabsHorizontal, "side": TabsVertical,
	} {
		got, err := key.apply(in, false)
		if err != nil || got != want {
			t.Errorf("%q -> %v, %v; want %q", in, got, err, want)
		}
	}
	if _, err := key.apply("diagonal", false); err == nil {
		t.Error("an unknown layout was accepted")
	}
	if key.Default != TabsHorizontal {
		t.Errorf("default %v", key.Default)
	}
}
