package timeline

import (
	"strings"
	"testing"
	"unicode"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var propMathFrags = []string{
	`x`, `2`, `^`, `_`, `{`, `}`, `\frac`, `\sqrt`, `\alpha`, `\sum`, `\begin{pmatrix}`, `\end{pmatrix}`, `&`, `\\`,
	` `, `+`, `(`, `)`, `\left(`, `\right)`, `\text{a}`, `\nope`, `é`, `日`, `A`, `-->`, `B`, `[`, `]`, `|`, `->>`, `:`,
	"\n", `graph TD`, `sequenceDiagram`,
}

func propMathSource(t *rapid.T, label string) string {
	parts := rapid.SliceOfN(rapid.SampledFrom(propMathFrags), 0, 25).Draw(t, label)
	return strings.Join(parts, "")
}

func noSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// shownAsSource reports whether lines draw src as an ordinary code block: the
// language label line, then the source, wrapped and indented but unchanged.
func shownAsSource(lines []string, lang, src string) bool {
	if len(lines) == 0 || !strings.Contains(render.Plain(lines[0]), lang) {
		return false
	}
	var body strings.Builder
	for _, l := range lines[1:] {
		body.WriteString(render.Plain(l))
	}
	return noSpace(body.String()) == noSpace(src)
}

// Feature: bellu-code-tui, Property 88: Math and diagram rendering is bounded and falls back to the source
// **Validates: Requirements 22.34, 22.35**
func TestPropMathAndDiagramFallBackToTheSource(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		src := propMathSource(t, "src")
		if strings.TrimSpace(src) == "" {
			return
		}
		width := rapid.IntRange(12, 60).Draw(t, "width")
		kinds := []struct {
			fence, lang string
			draw        func(string, int) ([]string, bool)
			body        string
		}{
			{"latex", "latex", func(s string, w int) ([]string, bool) { return RenderMathBlock(s, w, plainProfile) }, src},
			{"mermaid", "mermaid", func(s string, w int) ([]string, bool) { return RenderFlow(s, w, plainProfile) }, "graph TD\n" + src},
			{"mermaid", "mermaid", func(s string, w int) ([]string, bool) { return RenderSequence(s, w, plainProfile) }, "sequenceDiagram\n" + src},
		}
		for _, k := range kinds {
			if _, ok := k.draw(k.body, width); ok {
				continue // drawn: the width bound is Property 88's other test
			}
			// Mermaid picks the diagram by its first line, so the other
			// diagram kind may still draw the same text; skip when it does.
			if k.lang == "mermaid" {
				if _, ok := mermaidRenderer(CodeBlockCtx{Lang: "mermaid", Source: k.body, Width: width, Profile: plainProfile}); ok {
					continue
				}
			}
			out := RenderMarkdown("```"+k.fence+"\n"+k.body+"\n```", width, plainProfile)
			if !shownAsSource(out, k.lang, k.body) {
				t.Fatalf("%s source %q (width %d) not shown unchanged as a code block: %q", k.lang, k.body, width, out)
			}
		}
	})
}

// A diagram that parses but does not fit falls back to the source too.
// Feature: bellu-code-tui, Property 88: a drawing that does not fit returns the source
// **Validates: Requirements 22.35**
func TestPropDiagramThatDoesNotFitFallsBack(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		labels := rapid.SliceOfN(rapid.StringMatching(`[a-z]{3,10}`), 2, 5).Draw(t, "labels")
		var sb strings.Builder
		sb.WriteString("graph LR\n")
		for i, l := range labels {
			if i > 0 {
				sb.WriteString(" --> ")
			}
			sb.WriteString("N" + string(rune('a'+i)) + "[" + l + "]")
		}
		src := sb.String()
		full, ok := RenderFlow(src, 400, plainProfile)
		if !ok {
			t.Fatalf("chain %q must draw", src)
		}
		wide := 0
		for _, l := range full {
			wide = max(wide, render.Width(l))
		}
		width := rapid.IntRange(12, wide-1).Draw(t, "width")
		if _, ok := RenderFlow(src, width, plainProfile); ok {
			t.Fatalf("a drawing of width %d drew in %d", wide, width)
		}
		out := RenderMarkdown("```mermaid\n"+src+"\n```", width, plainProfile)
		if !shownAsSource(out, "mermaid", src) {
			t.Fatalf("source not shown at width %d: %q", width, out)
		}
	})
}

// Feature: bellu-code-tui, Property 88: for any prefix given while streaming the result is the render of the prefix or of the last valid prefix
// **Validates: Requirements 22.36**
func TestPropStreamingShowsPrefixOrLastValidPrefix(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		lastValid.mu.Lock()
		lastValid.m = map[string]string{}
		lastValid.mu.Unlock()
		src := []rune(propMathSource(t, "formula"))
		width := rapid.IntRange(8, 60).Draw(t, "width")
		draw := func(s string) ([]string, bool) { return RenderMathBlock(s, width, plainProfile) }
		var last []string
		haveLast := false
		for n := 0; n <= len(src); n++ {
			prefix := string(src[:n])
			got, ok := mathBlockRenderer(CodeBlockCtx{Lang: "latex", Source: prefix, Width: width, Profile: plainProfile, Open: true})
			if want, drew := draw(prefix); drew {
				last, haveLast = want, true
				if !ok || strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Fatalf("prefix %q: got %q, want its own render %q", prefix, got, want)
				}
				continue
			}
			if !haveLast {
				if ok {
					t.Fatalf("prefix %q drew with no valid prefix before it: %q", prefix, got)
				}
				continue
			}
			if !ok || strings.Join(got, "\n") != strings.Join(last, "\n") {
				t.Fatalf("prefix %q: got %q (ok %v), want the last valid render %q", prefix, got, ok, last)
			}
		}
	})
}
