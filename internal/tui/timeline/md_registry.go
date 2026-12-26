package timeline

import (
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// CodeBlockCtx is what a code block renderer receives.
type CodeBlockCtx struct {
	// Lang is the first word of the info string in lower case; "$$" for a block
	// between $$ lines.
	Lang string
	// Source is the text of the block without the fence lines (or the $$ lines).
	Source string
	// Width is the width the lines must fit.
	Width   int
	Profile theme.Profile
	// Open is true while the block has no closing fence yet, which is the case
	// of a block that is still streaming.
	Open bool
}

// CodeBlockRenderer draws a fenced code block of one language. It returns the
// lines, none wider than ctx.Width, and ok=true, or ok=false to let the
// ordinary code block draw the source. It must not panic; a panic counts as
// ok=false.
type CodeBlockRenderer func(ctx CodeBlockCtx) (lines []string, ok bool)

// InlineSpan is a piece of inline text with its style, as the Markdown renderer
// holds it before it wraps the paragraph.
type InlineSpan struct {
	Text                                   string
	Token                                  theme.Token // "" for the default text color
	Bold, Italic, Underline, Strike, Faint bool
	// Code marks the text of an inline code span; hooks leave it alone.
	Code bool
	// Break marks a hard line break; it has no text.
	Break bool
}

// InlineCtx is what an inline hook receives.
type InlineCtx struct {
	Width   int
	Profile theme.Profile
}

// InlineHook rewrites the spans of one paragraph, heading, list item or table
// cell before it is wrapped. It returns the spans to draw; it may split spans,
// change their style or replace their text. A hook that panics is skipped.
type InlineHook func(ctx InlineCtx, spans []InlineSpan) []InlineSpan

var mdReg = struct {
	mu      sync.RWMutex
	blocks  map[string]CodeBlockRenderer
	inlines []InlineHook
}{blocks: map[string]CodeBlockRenderer{}}

// RegisterCodeBlockRenderer sets the renderer of fenced code blocks with the
// language lang (compared in lower case). The language "$$" gets the blocks
// between two $$ lines. It panics on an empty language, a nil function or a
// language that already has a renderer. Call it from an init function.
func RegisterCodeBlockRenderer(lang string, fn CodeBlockRenderer) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" || fn == nil {
		panic("timeline: RegisterCodeBlockRenderer: needs a language and a function")
	}
	mdReg.mu.Lock()
	defer mdReg.mu.Unlock()
	if _, dup := mdReg.blocks[lang]; dup {
		panic("timeline: RegisterCodeBlockRenderer: duplicate language " + lang)
	}
	mdReg.blocks[lang] = fn
}

// RegisterInlineHook adds an inline hook. The hooks run in registration order
// on every paragraph-like run list. It panics on a nil function. Call it from
// an init function.
func RegisterInlineHook(fn InlineHook) {
	if fn == nil {
		panic("timeline: RegisterInlineHook: nil function")
	}
	mdReg.mu.Lock()
	defer mdReg.mu.Unlock()
	mdReg.inlines = append(mdReg.inlines, fn)
}

// codeBlockHook draws a block with the renderer of its language, if any.
func codeBlockHook(lang, src string, width int, p theme.Profile, open bool) (out []string, ok bool) {
	mdReg.mu.RLock()
	fn := mdReg.blocks[lang]
	mdReg.mu.RUnlock()
	if fn == nil {
		return nil, false
	}
	defer func() {
		if recover() != nil {
			out, ok = nil, false
		}
	}()
	out, ok = fn(CodeBlockCtx{Lang: lang, Source: src, Width: width, Profile: p, Open: open})
	if ok {
		for _, l := range out {
			if render.Width(l) > width {
				return nil, false // a renderer must fit; the source is drawn instead
			}
		}
	}
	return out, ok
}

func hasCodeBlockHook(lang string) bool {
	mdReg.mu.RLock()
	defer mdReg.mu.RUnlock()
	_, ok := mdReg.blocks[lang]
	return ok
}

// inlineHooks returns the registered hooks, nil when there are none.
func inlineHooks() []InlineHook {
	mdReg.mu.RLock()
	defer mdReg.mu.RUnlock()
	return mdReg.inlines
}

// applyInline runs the inline hooks over rs. With none registered it returns rs.
func applyInline(rs []run, width int, p theme.Profile) []run {
	hooks := inlineHooks()
	if len(hooks) == 0 {
		return rs
	}
	spans := make([]InlineSpan, len(rs))
	for i, x := range rs {
		spans[i] = InlineSpan{
			Text: x.text, Token: x.st.tok, Bold: x.st.bold, Italic: x.st.italic,
			Underline: x.st.under, Strike: x.st.strike, Faint: x.st.faint, Code: x.code, Break: x.brk,
		}
	}
	ctx := InlineCtx{Width: width, Profile: p}
	for _, h := range hooks {
		spans = runInline(h, ctx, spans)
	}
	out := make([]run, len(spans))
	for i, s := range spans {
		out[i] = run{
			text: s.Text, brk: s.Break, code: s.Code,
			st: style{tok: s.Token, bold: s.Bold, italic: s.Italic, under: s.Underline, strike: s.Strike, faint: s.Faint},
		}
	}
	return out
}

func runInline(h InlineHook, ctx InlineCtx, spans []InlineSpan) (out []InlineSpan) {
	defer func() {
		if recover() != nil {
			out = spans
		}
	}()
	return h(ctx, append([]InlineSpan(nil), spans...))
}

// dollarBlock reports whether block is a math block between $$ lines (or on one
// line), and returns the source between them. open is true when the closing $$
// is missing.
func dollarBlock(block string) (src string, closed, ok bool) {
	t := strings.TrimSpace(block)
	if !strings.HasPrefix(t, "$$") {
		return "", false, false
	}
	t = t[2:]
	if strings.HasSuffix(t, "$$") {
		return strings.TrimSpace(t[:len(t)-2]), true, true
	}
	return strings.TrimSpace(t), false, true
}
