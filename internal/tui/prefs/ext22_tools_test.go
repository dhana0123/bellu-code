package prefs

import "testing"

func TestImagePreviewPreferenceDefaultsToOn(t *testing.T) {
	p := Default()
	if !p.Bool(KeyImagePreview) {
		t.Fatal("tui.image_preview is off by default")
	}
	p.Ext = map[string]any{KeyImagePreview: false}
	if p.Bool(KeyImagePreview) {
		t.Fatal("the stored value is ignored")
	}
}
