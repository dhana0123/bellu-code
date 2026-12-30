package prefs

import "testing"

func TestComposerPrefsDefaultOnAndOverridable(t *testing.T) {
	p, warns := Parse(nil)
	if len(warns) != 0 || !p.Bool("paste_summary") || !p.Bool("file_context") {
		t.Fatalf("defaults: %+v %v", p.Ext, warns)
	}
	p, warns = Load(map[string]any{"paste_summary": false}, func(k string) string {
		if k == "BELLU_TUI_FILE_CONTEXT" {
			return "false"
		}
		return ""
	})
	if len(warns) != 0 || p.Bool("paste_summary") || p.Bool("file_context") {
		t.Fatalf("overrides: %+v %v", p.Ext, warns)
	}
	q, w := Parse(Marshal(p))
	if len(w) != 0 || q.Bool("paste_summary") || q.Bool("file_context") {
		t.Fatalf("round trip: %+v %v", q.Ext, w)
	}
}
