package dialogs

import (
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// uiStyle is the style the list dialogs paint with: the theme of the state of
// the last frame. The app sets it before it draws a dialog.
var uiStyle struct {
	mu sync.Mutex
	s  style
}

// SetStyle sets the theme the dialogs paint with from the state.
func SetStyle(st store.State) {
	uiStyle.mu.Lock()
	uiStyle.s = styleOf(st)
	uiStyle.mu.Unlock()
}

func curStyle() style {
	uiStyle.mu.Lock()
	defer uiStyle.mu.Unlock()
	return uiStyle.s
}

// rgb returns the color of a token, ok false without color.
func (s style) rgb(tok theme.Token) (theme.RGB, bool) {
	th := theme.Or(s.colors)
	if s.noColor || th == nil {
		return theme.RGB{}, false
	}
	mode := theme.Dark
	if s.light {
		mode = theme.Light
	}
	c, err := th.ColorAt(mode, tok, theme.Truecolor)
	return c, err == nil
}

// selectedRow draws the selected row on the primary color with dark text, as
// the Web_App marks the active item. Without color it is reverse video.
func (s style) selectedRow(text string, w int) string {
	if _, ok := s.rgb(tokPrimary); !ok {
		return selected(text, w)
	}
	bg := theme.BrandFill
	return "\x1b[48;2;" + itoa(int(bg.R)) + ";" + itoa(int(bg.G)) + ";" + itoa(int(bg.B)) + "m\x1b[38;2;12;12;12m" + render.Bold + fit(text, w) + render.Reset
}

// heading draws a section heading in the primary color and bold.
func (s style) heading(text string) string {
	if s.noColor {
		return render.Bold + text + render.Reset
	}
	return render.Bold + s.paint(tokPrimary, text)
}

// searchBox draws the search field as a box three rows high: a magnifier, the
// typed text with a cursor, or the placeholder in the weak color.
func (s style) searchBox(filter, placeholder string, w int) []string {
	inner := max(w-4, 1)
	text := s.paint("text-strong", filter) + s.paint(tokPrimary, "▏")
	plain := filter + "▏"
	if filter == "" {
		text = s.paint(tokPrimary, "▏") + s.paint(tokWeak, placeholder)
		plain = "▏" + placeholder
	}
	body := s.paint(tokPrimary, "⌕") + " " + text
	pw := 2 + render.Width(plain)
	if pw > inner {
		body = render.Truncate(body, inner)
		pw = inner
	}
	edge := func(t string) string { return s.paint(tokWeak, t) }
	return []string{
		edge("╭" + strings.Repeat("─", max(w-2, 0)) + "╮"),
		edge("│") + " " + body + strings.Repeat(" ", max(inner-pw, 0)) + " " + edge("│"),
		edge("╰" + strings.Repeat("─", max(w-2, 0)) + "╯"),
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [4]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// titleLine is a dialog title in bold with a weak hint at the right edge.
func titleLine(title, hint string, w int) string {
	st := curStyle()
	gap := w - render.Width(title) - render.Width(hint)
	if gap < 1 || hint == "" {
		return render.Bold + fit(title, w) + render.Reset
	}
	return render.Bold + title + render.Reset + strings.Repeat(" ", gap) + st.paint(tokWeak, hint)
}
