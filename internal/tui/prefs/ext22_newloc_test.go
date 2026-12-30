package prefs

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func TestNewSessionLocationDefaultsAndEnv(t *testing.T) {
	if got := Default().NewSessionLocation(); got != NewLocationLaunch {
		t.Fatalf("default %q", got)
	}
	env := map[string]string{"BELLU_TUI_NEW_SESSION_LOCATION": "inherit"}
	q, _ := Load(nil, func(k string) string { return env[k] })
	if q.NewSessionLocation() != NewLocationInherit {
		t.Fatalf("env %q", q.NewSessionLocation())
	}
	env["BELLU_TUI_NEW_SESSION_LOCATION"] = "elsewhere"
	q, warns := Load(nil, func(k string) string { return env[k] })
	if q.NewSessionLocation() != NewLocationLaunch || len(warns) == 0 {
		t.Fatalf("an invalid value keeps the default: %q %v", q.NewSessionLocation(), warns)
	}
}

// Feature: bellu-code-tui, Property 100: A new session inherits only a different worktree directory
// **Validates: Requirements 22.68, 22.69**
func TestNewLocationPropInheritsOnlyADifferentDirectory(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		mode := rapid.SampledFrom([]string{NewLocationLaunch, NewLocationInherit, "", "other"}).Draw(t, "mode")
		dir := func(label string) string {
			return rapid.SampledFrom([]string{"", "/p", "/p/", "/w/a", "/w/b/", "/w/a/"}).Draw(t, label)
		}
		project, current := dir("project"), dir("current")
		got := NewLocation(mode, project, current)
		trim := func(s string) string {
			for len(s) > 1 && s[len(s)-1] == '/' {
				s = s[:len(s)-1]
			}
			return s
		}
		want := ""
		if mode == NewLocationInherit && current != "" && trim(current) != trim(project) {
			want = current
		}
		if got != want {
			t.Fatalf("mode=%q project=%q current=%q: got %q want %q", mode, project, current, got, want)
		}
	})
}
