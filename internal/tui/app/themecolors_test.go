package app

import (
	"image/color"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func customTheme(t *testing.T, primary string) *theme.Theme {
	t.Helper()
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	c, ok := theme.HexRGB(primary)
	if !ok {
		t.Fatal("bad hex")
	}
	th.Name, th.ID = "Ember", "ember"
	th.Tokens[theme.Dark]["primary"] = c
	return th
}

// The views read the theme to paint from the state: deriving the Terminal
// theme puts it there, a fallback or choosing Bellu clears it (Requirement 21.103).
func TestTerminalThemeIsAppliedToTheState(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	m := r.h.Model()
	if m.State().Theme.Colors != nil {
		t.Fatal("the launch state must paint with Bellu")
	}
	r.run(keys.ActThemeTerminal) // headless: the timer fires with no answer, so Bellu is used
	if m.State().Theme.Colors != nil || m.State().Theme.Name != "bellu" {
		t.Fatalf("fallback must keep Bellu: %+v", m.State().Theme)
	}
	m.scr.palette = &term.PaletteReplies{}
	feedPalette(r, color.RGBA{240, 240, 240, 255}, color.RGBA{10, 10, 10, 255}, 16)
	th := m.TerminalTheme()
	if th == nil || m.State().Theme.Colors != th {
		t.Fatalf("derived theme is not in the state: %+v", m.State().Theme)
	}
	if c, _ := th.Color(theme.Dark, "primary"); !strings.EqualFold(c.Hex(), theme.PrimaryHex) {
		t.Fatalf("primary = %s", c.Hex())
	}
	if c, _ := m.State().Theme.Colors.Color(theme.Dark, "error"); c.Hex() != "#cc3333" {
		t.Fatalf("error = %s, want the palette red", c.Hex())
	}
	r.h.Send(ThemeChosen{Pick: dialogs.ThemePick{Name: "bellu"}})
	if m.State().Theme.Colors != nil || m.State().Prefs.Theme != "bellu" {
		t.Fatalf("choosing Bellu: %+v / %q", m.State().Theme, m.State().Prefs.Theme)
	}
}

// A low-contrast terminal falls back to Bellu and leaves no derived colors in the state.
func TestTerminalThemeLowContrastLeavesNoColors(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	m := r.h.Model()
	m.scr.palette = &term.PaletteReplies{}
	feedPalette(r, color.RGBA{120, 120, 120, 255}, color.RGBA{240, 240, 240, 255}, 16)
	if m.State().Theme.Colors != nil {
		t.Fatalf("colors after a fallback: %+v", m.State().Theme)
	}
}

// Custom themes the options know repaint on choice, on preview and from the
// saved preference at start; cancelling the preview restores the earlier colors.
func TestCustomThemeColorsFollowChoicePreviewAndPrefs(t *testing.T) {
	newSeams(t)
	ember := customTheme(t, "#112233")
	lookup := func(name string) *theme.Theme {
		if name == "Ember" {
			return ember
		}
		return nil
	}
	r := newScrRig(t, true)
	r.h = NewHeadless(Options{Registry: r.reg, Runner: &Runner{API: r.core}, Prefs: prefs.Default(), Themes: lookup}, 80, 24)
	m := r.h.Model()
	r.h.Send(dialogs.ThemePreview{Name: "Ember"})
	if m.State().Theme.Colors != ember {
		t.Fatal("preview did not apply the custom theme")
	}
	r.h.Send(dialogs.ThemePreview{Name: "bellu"})
	if m.State().Theme.Colors != nil {
		t.Fatal("cancelled preview did not restore Bellu")
	}
	r.h.Send(ThemeChosen{Pick: dialogs.ThemePick{Name: "Ember"}})
	if m.State().Theme.Colors != ember || m.State().Prefs.Theme != "Ember" {
		t.Fatalf("choice: %+v / %q", m.State().Theme, m.State().Prefs.Theme)
	}
	if got := r.lastPatch(t)["theme"]; got != "Ember" {
		t.Fatalf("saved theme = %v", got)
	}
	pr := prefs.Default()
	pr.Theme = "Ember"
	h2 := NewHeadless(Options{Registry: NewRegistry(), Prefs: pr, Themes: lookup}, 80, 24)
	if h2.State().Theme.Colors != ember || h2.State().Theme.Name != "Ember" {
		t.Fatalf("saved theme not in use at start: %+v", h2.State().Theme)
	}
	pr.Theme = "Missing"
	if NewHeadless(Options{Registry: NewRegistry(), Prefs: pr, Themes: lookup}, 80, 24).State().Theme.Colors != nil {
		t.Fatal("an unknown saved theme must leave Bellu in use")
	}
}

// The tab marks paint with the theme of the state, not always with Bellu.
func TestTabMarkPaintsWithTheStateTheme(t *testing.T) {
	st := store.State{}
	st.Theme.Colors = customTheme(t, "#112233")
	if got := PaintIn(st.Theme.Colors, "primary", "x"); !strings.Contains(got, "38;2;17;34;51m") {
		t.Fatalf("PaintIn = %q", got)
	}
	if got := Paint("primary", "x"); !strings.Contains(got, "38;2;255;127;94m") {
		t.Fatalf("Paint = %q", got)
	}
}
