package timeline

import (
	"strconv"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// RenderMathBlock draws a formula as a box of box-drawing characters with the
// linearized text inside: the text in the text-strong token, brackets in
// text-weak, and a line wider than the box cut with a "…" marker. It returns
// ok=false when the formula cannot be converted (see LinearizeMath) or when
// width leaves no room for a box, and then the caller draws the source.
func RenderMathBlock(src string, width int, p theme.Profile) ([]string, bool) {
	lines, ok := linearizeMathLines(src)
	if !ok || width < 5 {
		return nil, false
	}
	inner := 0
	for _, l := range lines {
		inner = max(inner, render.Width(l))
	}
	inner = min(inner, width-4)
	pt := painter{p: p}
	border := style{tok: "text-weak"}
	out := make([]string, 0, len(lines)+2)
	out = append(out, pt.paint(border, "╭"+strings.Repeat("─", inner+2)+"╮"))
	for _, l := range lines {
		l = render.Truncate(l, inner)
		pad := strings.Repeat(" ", max(inner-render.Width(l), 0))
		out = append(out, pt.paint(border, "│ ")+paintFormula(pt, l)+pad+pt.paint(border, " │"))
	}
	out = append(out, pt.paint(border, "╰"+strings.Repeat("─", inner+2)+"╯"))
	return out, true
}

// paintFormula paints a formula text with the brackets in text-weak.
func paintFormula(pt painter, s string) string {
	var b, cur strings.Builder
	weak := false
	flush := func() {
		tok := theme.Token("text-strong")
		if weak {
			tok = "text-weak"
		}
		b.WriteString(pt.paint(style{tok: tok}, cur.String()))
		cur.Reset()
	}
	for _, r := range s {
		w := strings.ContainsRune("()[]{}⟨⟩⌊⌋⌈⌉", r)
		if w != weak {
			flush()
			weak = w
		}
		cur.WriteRune(r)
	}
	flush()
	return b.String()
}

// lastValid keeps, for each language and width, the source that last drew
// successfully, so that a block that is still streaming keeps showing the last
// version that parsed (Requirement 22.36).
var lastValid = struct {
	mu sync.Mutex
	m  map[string]string
}{m: map[string]string{}}

const lastValidMax = 64

// cachedDraw draws src with draw. While the block is open and src does not
// draw, it draws the last valid source that src starts with, if there is one.
func cachedDraw(ctx CodeBlockCtx, draw func(src string) ([]string, bool)) ([]string, bool) {
	key := ctx.Lang + "|" + strconv.Itoa(ctx.Width)
	if lines, ok := draw(ctx.Source); ok {
		lastValid.mu.Lock()
		if _, have := lastValid.m[key]; !have && len(lastValid.m) >= lastValidMax {
			lastValid.m = map[string]string{}
		}
		lastValid.m[key] = ctx.Source
		lastValid.mu.Unlock()
		return lines, true
	}
	if !ctx.Open {
		return nil, false
	}
	lastValid.mu.Lock()
	prev, have := lastValid.m[key]
	lastValid.mu.Unlock()
	if !have || !strings.HasPrefix(ctx.Source, prev) {
		return nil, false
	}
	return draw(prev)
}

// mathBlockRenderer draws the `latex`, `math` and `$$` blocks.
func mathBlockRenderer(ctx CodeBlockCtx) ([]string, bool) {
	return cachedDraw(ctx, func(src string) ([]string, bool) {
		return RenderMathBlock(src, ctx.Width, ctx.Profile)
	})
}
