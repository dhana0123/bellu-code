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

// ModalBG is the background of the dialogs: a gray a step lighter than the
// screen and the Composer, so a dialog stands out as a card.
func ModalBG(th *theme.Theme, light bool) (theme.RGB, bool) {
	th = theme.Or(th)
	if th == nil {
		return theme.RGB{}, false
	}
	mode := theme.Dark
	if light {
		mode = theme.Light
	}
	c, err := th.ColorAt(mode, "surface-raised-base-hover", theme.Truecolor)
	if err != nil {
		return theme.RGB{}, false
	}
	if light {
		return render.Blend(c, theme.RGB{}, 0.04), true
	}
	return render.Blend(c, theme.RGB{R: 255, G: 255, B: 255}, 0.03), true
}

// chipRGB is the gray of the search field and the keycaps: lighter than the
// dialog background.
func (s style) chipRGB() (theme.RGB, bool) {
	bg, ok := ModalBG(s.colors, s.light)
	if !ok || s.noColor {
		return theme.RGB{}, false
	}
	if s.light {
		return render.Blend(bg, theme.RGB{}, 0.08), true
	}
	return render.Blend(bg, theme.RGB{R: 255, G: 255, B: 255}, 0.09), true
}

// searchBox draws the search field as one row on a lighter gray: a magnifier
// and the typed text with a cursor, or the placeholder in the weak color.
// Without color it is the field with a `>` mark.
func (s style) searchBox(filter, placeholder string, w int) []string {
	c, ok := s.chipRGB()
	if !ok {
		text := "> " + filter
		if filter == "" {
			text = "> " + placeholder
		}
		return []string{fit(text, w)}
	}
	bg := render.BG(c.R, c.G, c.B)
	text := s.paint("text-strong", filter) + s.paint(tokPrimary, "▏")
	plain := filter + "▏"
	if filter == "" {
		text = s.paint(tokPrimary, "▏") + s.paint(tokWeak, placeholder)
		plain = "▏" + placeholder
	}
	body := " " + s.paint(tokPrimary, "⌕") + " " + text
	pw := 3 + render.Width(plain)
	if pw > w-1 {
		body = render.Truncate(body, w-1)
		pw = w - 1
	}
	body = strings.ReplaceAll(body, render.Reset, render.Reset+bg)
	return []string{bg + body + strings.Repeat(" ", max(w-pw, 0)) + render.Reset, ""}
}

// keycaps draws a shortcut hint such as `<leader>n, alt+1` as one chip per
// key, the leader written as `ctrl+x`. It returns the text and its width.
// Without color the hint is the weak text.
func (s style) keycaps(h string) (string, int) {
	c, ok := s.chipRGB()
	if !ok {
		return s.paint(tokWeak, h), render.Width(h)
	}
	bg := render.BG(c.R, c.G, c.B)
	var b strings.Builder
	n := 0
	for i, k := range strings.Split(h, ", ") {
		k = strings.ReplaceAll(strings.TrimSpace(k), "<leader>", "ctrl+x ")
		if i > 0 {
			b.WriteString(" ")
			n++
		}
		b.WriteString(bg + " " + s.paint("text-strong", k) + bg + " " + render.Reset)
		n += render.Width(k) + 2
	}
	return b.String(), n
}

// isKeyHint reports whether a row hint is a shortcut (`ctrl+p`, `alt+3`,
// `<leader>n`, `f2`, `esc`) rather than other text such as an age.
func isKeyHint(h string) bool {
	h = strings.TrimSpace(h)
	switch {
	case h == "":
		return false
	case strings.Contains(h, "+") && !strings.HasPrefix(h, "+"), strings.HasPrefix(h, "<leader>"):
		return true
	case len(h) >= 2 && len(h) <= 3 && (h[0] == 'f' || h[0] == 'F') && h[1] >= '0' && h[1] <= '9':
		return true
	}
	switch strings.ToLower(h) {
	case "esc", "enter", "return", "tab", "space", "up", "down", "home", "end", "pageup", "pagedown":
		return true
	}
	return false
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
