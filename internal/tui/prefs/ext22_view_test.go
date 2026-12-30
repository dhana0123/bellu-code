package prefs

import "testing"

func TestView22Defaults(t *testing.T) {
	p := Default()
	if p.String(KeySubmitScroll) != SubmitScrollBottom || !p.Bool(KeyScrollbar) || p.String(KeyVerbosity) != VerbosityMedium {
		t.Fatalf("defaults: %q %v %q", p.String(KeySubmitScroll), p.Bool(KeyScrollbar), p.String(KeyVerbosity))
	}
}

func TestView22LoadEnvFileAndInvalid(t *testing.T) {
	section := map[string]any{"tui.verbosity": "low", "tui.scrollbar": true, "tui.submit_scroll": "keep"}
	p, warns := Load(section, func(string) string { return "" })
	if len(warns) != 0 || p.String(KeyVerbosity) != "low" || !p.Bool(KeyScrollbar) || p.String(KeySubmitScroll) != "keep" {
		t.Fatalf("file: %v %+v", warns, p.Ext)
	}
	env := map[string]string{"BELLU_TUI_VERBOSITY": "high"}
	p, _ = Load(section, func(k string) string { return env[k] })
	if p.String(KeyVerbosity) != "high" {
		t.Fatalf("the environment wins: %q", p.String(KeyVerbosity))
	}
	p, warns = Load(map[string]any{"tui.verbosity": "loud", "tui.submit_scroll": "sideways"}, func(string) string { return "" })
	if len(warns) != 2 || p.String(KeyVerbosity) != VerbosityMedium || p.String(KeySubmitScroll) != SubmitScrollBottom {
		t.Fatalf("invalid values must be ignored with a warning: %v %+v", warns, p.Ext)
	}
}
