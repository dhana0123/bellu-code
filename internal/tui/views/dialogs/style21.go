package dialogs

import (
	"os"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Theme tokens the dialogs of Requirement 21 use.
const (
	tokPrimary theme.Token = "primary"
	tokSuccess theme.Token = "success"
	tokError   theme.Token = "error"
	tokWarning theme.Token = "warning"
	tokWeak    theme.Token = "text-weak"
)

// style paints text with Bellu_Theme tokens. The zero value paints in the dark
// palette. With NO_COLOR set it adds no color: callers keep a symbol or an
// attribute that tells the states apart.
type style struct {
	light   bool
	noColor bool
	colors  *theme.Theme // nil: the Bellu theme
}

// styleOf returns the style for the theme mode of the state.
func styleOf(st store.State) style {
	return style{light: st.Theme.Mode == "light", noColor: os.Getenv("NO_COLOR") != "", colors: st.Theme.Colors}
}

// paint colors s with the foreground of the token.
func (s style) paint(tok theme.Token, text string) string {
	th := theme.Or(s.colors)
	if s.noColor || th == nil || text == "" {
		return text
	}
	mode := theme.Dark
	if s.light {
		mode = theme.Light
	}
	c, err := th.ColorAt(mode, tok, theme.Truecolor)
	if err != nil {
		return text
	}
	return render.FG(c.R, c.G, c.B) + text + render.Reset
}

// errLine returns a line in the error token. Without color the "!" mark and
// bold keep it apart from other text.
func (s style) errLine(text string) string {
	if s.noColor {
		return render.Bold + "! " + text + render.Reset
	}
	return s.paint(tokError, "! "+text)
}
