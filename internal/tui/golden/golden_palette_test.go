package golden

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// paletteApp opens the Command_Palette over a session and types query.
func paletteApp(t *testing.T, sz size, query string) *app.Headless {
	h := leaderApp(t, sz)
	h.Send(app.RunAction{Action: keys.ActPalette})
	for _, r := range query {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return h
}

// The palette while the search is empty: the Suggested group first.
func TestPaletteEmptySearch(t *testing.T) {
	eachLeaderSize(t, "palette_empty", func(t *testing.T, sz size) *app.Headless {
		return paletteApp(t, sz, "")
	})
}

// The palette while searching: plain titles, the group in the right column.
func TestPaletteSearching(t *testing.T) {
	eachLeaderSize(t, "palette_search", func(t *testing.T, sz size) *app.Headless {
		return paletteApp(t, sz, "thinking")
	})
}
