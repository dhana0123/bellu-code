package dialogs

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// The theme dialog offers the Terminal theme (Requirement 21.102) and lists a
// custom theme that failed to load with its error, without letting the user
// choose it (Requirement 21.105).
func TestThemeDialogListsTerminalAndFailedThemes(t *testing.T) {
	st := store.NewState()
	st.Theme = store.ThemeState{Name: "bellu", Mode: "dark"}
	failed := theme.LoadFailure{Name: "broken", Err: "token \"x\": bad color\nsecond line"}
	d := NewThemeDialog(st, []string{"nord"}, failed)
	out := strings.Join(d.Render(70, 16), "\n")
	for _, want := range []string{"Terminal", "nord", "broken", "failed: token"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "second line") {
		t.Fatalf("only the first error line is shown:\n%s", out)
	}
	// The failed row is last and cannot be chosen.
	d.Key(k("end"))
	if r := d.Key(k("enter")); r.Done || r.Accepted {
		t.Fatalf("a failed theme must not be chosen: %+v", r)
	}
	// Choosing the Terminal row yields the pick the app answers with the palette query.
	d = NewThemeDialog(st, nil)
	d.Key(k("end"))
	if r := d.Key(k("enter")); r.Value != (ThemePick{Name: theme.TerminalThemeName}) {
		t.Fatalf("got %+v", r)
	}
}
