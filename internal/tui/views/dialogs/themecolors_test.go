package dialogs

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// The dialogs of Requirement 21 paint with the theme of the state (THM-007).
func TestDialogStylePaintsWithTheStateTheme(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := theme.HexRGB("#102030")
	th.Tokens[theme.Dark][tokError] = c
	var st store.State
	if got := styleOf(st).paint(tokError, "x"); strings.Contains(got, "38;2;16;32;48m") {
		t.Fatalf("Bellu painted with the custom color: %q", got)
	}
	st.Theme.Colors = th
	if got := styleOf(st).paint(tokError, "x"); !strings.Contains(got, "38;2;16;32;48m") {
		t.Fatalf("state theme ignored: %q", got)
	}
}
