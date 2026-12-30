package pages

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// hintBar draws the key hints of a page, such as `↑↓ select  s scan  esc
// back`, as the Composer footer does: each key a keycap (the key on a small
// gray chip) and its word in the weak text. The hints are separated by two
// spaces; the key is the first word of a hint. Hints that do not fit in w
// cells are left out from the end.
func hintBar(env app.Env, nc bool, hint string, w int) string {
	prof := theme.Profile{Theme: theme.Or(env.State.Theme.Colors), Mode: theme.Dark, Depth: theme.Truecolor, NoColor: nc}
	if env.State.Theme.Mode == "light" {
		prof.Mode = theme.Light
	}
	if nc || prof.Theme == nil {
		return render.Truncate(hint, w)
	}
	var b strings.Builder
	used := 0
	for _, h := range strings.Split(hint, "  ") {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		key, word, _ := strings.Cut(h, " ")
		cw := composerui.KeyCapWidth(prof, key)
		if word != "" {
			cw += 1 + render.Width(word)
		}
		gap := 0
		if used > 0 {
			gap = 2
		}
		if used+gap+cw > w {
			break
		}
		if gap > 0 {
			b.WriteString("  ")
		}
		b.WriteString(composerui.KeyCap(prof, key))
		if word != "" {
			b.WriteString(" " + paint(env, nc, tokWeak, word))
		}
		used += gap + cw
	}
	return b.String()
}
