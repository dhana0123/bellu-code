package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
)

// markdownSource reports whether `tui.markdown_source` is on: message and
// reasoning text show as the Core returned it (Requirements 21.85, 21.86).
func markdownSource(env app.Env) bool { return env.State.Prefs.Bool(prefs.KeyMarkdownSource) }

// renderKey is the part of the render cache key that is not a row or a width:
// the theme and the markdown source setting, so toggling the setting redraws
// every cached row.
func renderKey(env app.Env) string {
	k := themeKey(env)
	if markdownSource(env) {
		k += "/src"
	}
	return k
}

// reasoningLines renders a reasoning block in one muted style. Collapsed it is
// the one-line summary; expanded it is the text rendered as markdown with the
// color of every run replaced by `text-weak`, or as source text while the
// markdown source setting is on (Requirements 21.84, 21.86).
func reasoningLines(text string, width int, expanded, source bool, prof theme.Profile) []string {
	if !expanded {
		return clip([]string{timeline.MutedLine("▸ Thinking: "+firstLine(text), prof)}, width)
	}
	out := []string{timeline.MutedLine("▾ Thinking", prof)}
	body := timeline.RenderText(text, max(width-2, 1), prof, source, true)
	for _, l := range body {
		if source {
			l = timeline.MutedLine(l, prof)
		}
		out = append(out, "  "+l)
	}
	return clip(out, width)
}
