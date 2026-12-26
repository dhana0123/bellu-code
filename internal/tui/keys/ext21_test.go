package keys_test

// Tests of the keybinding configuration of Requirement 21 (task 22.33) across
// the preference parser and the resolver, the path the TUI takes at startup:
// every action name of reference_actions.json is accepted in the `tui`
// keybindings without a diagnostic (Requirement 21.98), and an entry that asks
// for the release event is reported and the action keeps its default
// (Requirement 21.97).

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/parity"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
)

func userBindings(p prefs.Prefs) map[keys.Action][]string {
	out := map[keys.Action][]string{}
	for a, seqs := range p.Keybindings {
		out[keys.Action(a)] = seqs
	}
	return out
}

func TestEveryReferenceActionIsAcceptedInTheConfiguration(t *testing.T) {
	names := parity.ReferenceActions()
	raw := map[string]any{}
	for _, n := range names {
		raw[n] = "none" // unbinding never conflicts, so only the name is checked
	}
	p, warns := prefs.Parse(map[string]any{"keybindings": raw})
	if len(warns) != 0 {
		t.Fatalf("warnings %v", warns)
	}
	if len(p.Keybindings) != len(names) {
		t.Fatalf("%d of %d entries kept", len(p.Keybindings), len(names))
	}
	_, diags := keys.Resolve(keys.Defaults(), userBindings(p))
	for _, d := range diags {
		if d.Kind == keys.Invalid {
			t.Errorf("%s: %s", d.Action, d.Message)
		}
	}
}

func TestReleaseBindingIsReportedAtStartupAndKeepsTheDefault(t *testing.T) {
	def, _ := keys.Resolve(keys.Defaults(), nil)
	want := def.Display(keys.ActPalette)
	if want == "" {
		t.Fatal("the palette has no default key")
	}
	p, warns := prefs.Parse(map[string]any{"keybindings": map[string]any{
		string(keys.ActPalette): map[string]any{"key": "ctrl+k", "event": "release"},
		string(keys.ActHelp):    map[string]any{"key": "f1", "event": "press"},
	}})
	if len(warns) != 1 {
		t.Fatalf("warnings %v", warns)
	}
	if msg := warns[0].String(); !strings.Contains(msg, string(keys.ActPalette)) || !strings.Contains(msg, "release") {
		t.Fatalf("the report does not name the entry and the event: %q", msg)
	}
	r, diags := keys.Resolve(keys.Defaults(), userBindings(p))
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v", diags)
	}
	if got := r.Display(keys.ActPalette); got != want {
		t.Fatalf("palette key %q, want the default %q", got, want)
	}
	if got := r.Display(keys.ActHelp); got != "f1" {
		t.Fatalf("the press entry was not applied: help key %q", got)
	}
}
