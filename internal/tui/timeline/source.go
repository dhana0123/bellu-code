package timeline

import (
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// MutedToken is the token that recolors reasoning text (Requirement 21.84).
const MutedToken theme.Token = "text-weak"

// RenderSource shows text exactly as the Core returned it, wrapped at width
// cells, with no markdown rendering (Requirement 21.86). Line breaks are kept;
// the only change is that spaces at a wrap point are dropped.
func RenderSource(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	return render.Wrap(text, width)
}

// RenderMuted renders reasoning markdown in one muted color: every run takes
// the `text-weak` token, so code, emphasis and headings keep their bold,
// italic, strike-through and underline but not their own colors, and the block
// stays distinct from assistant text (Requirement 21.84).
func RenderMuted(src string, width int, p theme.Profile) []string {
	if width < 1 {
		width = 1
	}
	pt := painter{p: p, mute: MutedToken}
	var out []string
	for _, b := range splitBlocks(src) {
		out = appendBlock(out, renderBlockText(b, width, pt))
	}
	return out
}

// RenderText renders message or reasoning text. With sourceMode it is the
// text as returned; without, assistant text uses markdown and muted selects
// the reasoning style (Requirement 21.85, 21.86).
func RenderText(text string, width int, p theme.Profile, sourceMode, muted bool) []string {
	switch {
	case sourceMode:
		return RenderSource(text, width)
	case muted:
		return RenderMuted(text, width, p)
	}
	return RenderMarkdown(text, width, p)
}

// MutedLine paints one line of text in the muted color of reasoning blocks.
func MutedLine(text string, p theme.Profile) string {
	return painter{p: p, mute: MutedToken}.paint(style{}, text)
}
