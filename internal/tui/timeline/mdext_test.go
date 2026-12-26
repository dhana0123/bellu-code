package timeline

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"pgregory.net/rapid"
)

var plainProfile = theme.Profile{NoColor: true}

func TestMdextLinearizeMath(t *testing.T) {
	cases := map[string]string{
		`x^2+y_1`:                        "x²+y₁",
		`\alpha + \beta \le \Omega`:      "α + β ≤ Ω",
		`\frac{a}{b}`:                    "a/b",
		`\frac{a+b}{2}`:                  "(a+b)/2",
		`\sqrt{x}`:                       "√x",
		`\sqrt{x^2+1}`:                   "√(x²+1)",
		`\sqrt[3]{x}`:                    "∛x",
		`\sum_{i=1}^{n} i`:               "∑ᵢ₌₁ⁿ i",
		`a \ne b \times c \cdot d`:       "a ≠ b × c · d",
		`\int_0^\infty e^{-x} dx`:        "∫₀^∞ e⁻ˣ dx",
		`A \subset B \cup C \in S \to T`: "A ⊂ B ∪ C ∈ S → T",
		`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`: "(a, b; c, d)",
		`\begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}`: "[1, 2; 3, 4]",
		`\mathbb{R}^n`:     "ℝⁿ",
		`x^{q}`:            "x^q",
		`x^{a+q}`:          "x^(a+q)",
		`\sin\theta`:       "sin θ",
		`\text{if } x > 0`: "if x > 0",
		`a \\ b`:           "a; b",
		`\left( x \right)`: "( x )",
	}
	for in, want := range cases {
		if got, ok := LinearizeMath(in); !ok || got != want {
			t.Errorf("LinearizeMath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestMdextLinearizeMathRejects(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("{", n) + "x" + strings.Repeat("}", n) }
	for name, in := range map[string]string{
		"unknown command":  `\notacommand{x}`,
		"open brace":       `{x`,
		"stray brace":      `x}`,
		"empty":            `  `,
		"escape sequence":  "x\x1b[31m",
		"dollar":           `a $ b`,
		"unknown env":      `\begin{foo} a \end{foo}`,
		"unclosed env":     `\begin{pmatrix} a & b`,
		"mismatched env":   `\begin{pmatrix} a \end{bmatrix}`,
		"too deep":         deep(MaxMathDepth + 50),
		"too long":         strings.Repeat("x", MaxMathChars+1),
		"end without open": `a \end{pmatrix}`,
	} {
		if got, ok := LinearizeMath(in); ok {
			t.Errorf("%s: LinearizeMath returned %q", name, got)
		}
	}
	if _, ok := LinearizeMath(deep(100)); !ok {
		t.Error("nesting of 100 levels is within the limit")
	}
	if _, ok := LinearizeMath(strings.Repeat("x", MaxMathChars)); !ok {
		t.Error("exactly the limit is allowed")
	}
}

func TestMdextInlineMath(t *testing.T) {
	got := strings.Join(RenderMarkdown(`Let $x_1 + y_2$ and \(a^2\) hold, costs $5 or $6, `+"`$x^2$`"+` and $\bad$ stay.`, 100, plainProfile), "\n")
	for _, want := range []string{"x₁ + y₂", "a²", "$5 or $6", "$x^2$", `$\bad$`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, `\(`) {
		t.Errorf("delimiters stayed: %q", got)
	}
	if got := RenderMarkdown("**$x^2$** bold", 40, plainProfile); len(got) != 1 || !strings.Contains(got[0], "x²") {
		t.Errorf("math inside emphasis: %q", got)
	}
}

func TestMdextInlineMathStyle(t *testing.T) {
	spans := mathInlineHook(InlineCtx{}, []InlineSpan{{Text: "a $x", Bold: true}, {Text: "_1$ b"}})
	if len(spans) != 3 || spans[1].Text != "x₁" || spans[1].Token != mathToken || !spans[1].Bold {
		t.Fatalf("%+v", spans)
	}
	same := []InlineSpan{{Text: "no math"}}
	if got := mathInlineHook(InlineCtx{}, same); &got[0] != &same[0] {
		t.Fatal("text without math must come back unchanged")
	}
}

func TestMdextMathBlocks(t *testing.T) {
	for _, src := range []string{"```latex\n\\frac{1}{2}\n```", "```math\n\\frac{1}{2}\n```", "$$\n\\frac{1}{2}\n$$"} {
		got := RenderMarkdown(src, 30, plainProfile)
		want := []string{"╭─────╮", "│ 1/2 │", "╰─────╯"}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: %q", src, got)
		}
	}
	// Brackets use text-weak, the formula text-strong.
	lines, ok := RenderMathBlock(`(x)`, 20, mdProfile(t))
	if !ok || !strings.Contains(lines[1], "\x1b[38;2;") {
		t.Fatalf("no color in %q", lines)
	}
	// A formula wider than the box is cut with a marker.
	lines, ok = RenderMathBlock(`aaaaaaaaaa+bbbbbbbbbb`, 12, plainProfile)
	if !ok || !strings.Contains(lines[1], "…") || widest(lines) != 12 {
		t.Fatalf("%q %v", lines, ok)
	}
	// Source falls back to the ordinary code block.
	got := RenderMarkdown("```latex\n\\nope{x}\n```", 30, plainProfile)
	if !strings.Contains(strings.Join(got, "\n"), `\nope{x}`) || strings.Contains(strings.Join(got, "\n"), "╭") {
		t.Fatalf("%q", got)
	}
	if got := RenderMarkdown("$$$ cost\n\nplain", 30, plainProfile); got[0] != "$$$ cost" {
		t.Fatalf("%q", got)
	}
}

func TestMdextStreamingKeepsLastValid(t *testing.T) {
	ctx := func(src string, open bool) CodeBlockCtx {
		return CodeBlockCtx{Lang: "latex", Source: src, Width: 33, Profile: plainProfile, Open: open}
	}
	valid, ok := mathBlockRenderer(ctx(`x^2 +`, true))
	if !ok {
		t.Fatal("a prefix that parses must draw")
	}
	got, ok := mathBlockRenderer(ctx(`x^2 + \fra`, true))
	if !ok || strings.Join(got, "|") != strings.Join(valid, "|") {
		t.Fatalf("open block must show the last valid prefix: %q %v", got, ok)
	}
	// A closed block does not use the cache, and a source that is not an extension does not either.
	if _, ok := mathBlockRenderer(ctx(`x^2 + \fra`, false)); ok {
		t.Fatal("closed block with a bad formula must fall back")
	}
	if _, ok := mathBlockRenderer(ctx(`y + \fra`, true)); ok {
		t.Fatal("a source that does not start with the last valid one must fall back")
	}
	// Through the markdown stream.
	s := NewMarkdownStream(plainProfile)
	a := s.Render("```math\nz_1 \\le", 34)
	b := s.Render("```math\nz_1 \\le \\wat", 34)
	if strings.Join(a, "|") != strings.Join(b, "|") || !strings.Contains(strings.Join(b, ""), "z₁") {
		t.Fatalf("%q vs %q", a, b)
	}
}

func TestMdextMarkdownSourceShowsSource(t *testing.T) {
	src := "inline $x^2$ and\n\n$$\n\\frac{a}{b}\n$$\n"
	got := strings.Join(RenderText(src, 40, plainProfile, true, false), "\n")
	if !strings.Contains(got, "$x^2$") || !strings.Contains(got, `\frac{a}{b}`) || strings.Contains(got, "╭") {
		t.Fatalf("%q", got)
	}
}

func TestMdextFlow(t *testing.T) {
	src := "graph TD\n A[Start] --> B{Ok?}\n B -->|yes| C[Go]\n B -->|no| D(Stop)\n C --> E\n D --> E"
	got, ok := RenderFlow(src, 80, plainProfile)
	if !ok {
		t.Fatal("flowchart must draw")
	}
	text := strings.Join(got, "\n")
	for _, want := range []string{"Start", "Ok?", "Go", "Stop", "E", "yes", "no", "▼", "┌", "╭"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if widest(got) > 80 {
		t.Errorf("too wide:\n%s", text)
	}
	again, _ := RenderFlow(src, 80, plainProfile)
	if strings.Join(again, "\n") != text {
		t.Error("not deterministic")
	}
	lr, ok := RenderFlow("flowchart LR\n A --> B --> C\n C --> A\n A -- note --> C", 80, plainProfile)
	if !ok || !strings.Contains(strings.Join(lr, "\n"), "▶") || !strings.Contains(strings.Join(lr, "\n"), "note") {
		t.Fatalf("%v\n%s", ok, strings.Join(lr, "\n"))
	}
	if two, ok := RenderFlow("graph TD\nA[line one<br/>line two] --> B", 80, plainProfile); !ok || len(two) < 6 {
		t.Fatalf("multi-line label: %q %v", two, ok)
	}
}

func TestMdextFlowFallbacks(t *testing.T) {
	for name, src := range map[string]string{
		"direction BT":  "graph BT\nA --> B",
		"subgraph":      "graph TD\nsubgraph s\nA --> B\nend",
		"other diagram": "pie\n\"a\": 1",
		"bad syntax":    "graph TD\nA ==> ??",
		"self loop":     "graph TD\nA --> A",
		"empty":         "graph TD",
		"escape":        "graph TD\nA[\"x\x1b[31m\"] --> B",
		"ampersand":     "graph TD\nA & B --> C",
	} {
		if got, ok := RenderFlow(src, 80, plainProfile); ok {
			t.Errorf("%s drew:\n%s", name, strings.Join(got, "\n"))
		}
	}
	if _, ok := RenderFlow("graph LR\nA[a long label here] --> B[another long label]", 20, plainProfile); ok {
		t.Error("a drawing wider than the width must fall back")
	}
	if got := RenderMarkdown("```mermaid\ngraph BT\nA --> B\n```", 40, plainProfile); !strings.Contains(strings.Join(got, "\n"), "graph BT") {
		t.Errorf("source not shown: %q", got)
	}
}

func TestMdextSequence(t *testing.T) {
	src := "sequenceDiagram\n participant A as Alice\n A->>B: Hello Bob\n B-->>A: Hi\n A->>A: think\n Note over A,B: done"
	got, ok := RenderSequence(src, 80, plainProfile)
	if !ok {
		t.Fatal("sequence diagram must draw")
	}
	text := strings.Join(got, "\n")
	for _, want := range []string{"Alice", "│ B │", "Hello Bob", "Hi", "think", "done", "▶", "◀", "┄"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if widest(got) > 80 {
		t.Errorf("too wide:\n%s", text)
	}
	for name, bad := range map[string]string{
		"loop":     "sequenceDiagram\nloop every day\nA->>B: x\nend",
		"alt":      "sequenceDiagram\nalt a\nA->>B: x\nend",
		"no arrow": "sequenceDiagram\nA B: x",
		"header":   "sequence\nA->>B: x",
	} {
		if _, ok := RenderSequence(bad, 80, plainProfile); ok {
			t.Errorf("%s drew", name)
		}
	}
	if _, ok := RenderSequence(src, 15, plainProfile); ok {
		t.Error("too wide must fall back")
	}
	if got := RenderMarkdown("```mermaid\nsequenceDiagram\nA->>B: hi\n```", 60, plainProfile); !strings.Contains(strings.Join(got, "\n"), "│ A │") {
		t.Errorf("mermaid block: %q", got)
	}
}

// Feature: bellu-code-tui, Property 88: Math and diagram rendering is bounded and falls back to the source
// **Validates: Requirements 22.33, 22.34, 22.35, 22.36**
func TestMdextPropRenderingBounded(t *testing.T) {
	frag := rapid.SampledFrom([]string{
		`x`, `2`, `^`, `_`, `{`, `}`, `\frac`, `\sqrt`, `\alpha`, `\sum`, `\begin{pmatrix}`, `\end{pmatrix}`, `&`, `\\`,
		` `, `+`, `(`, `)`, `\left(`, `\right)`, `\text{a}`, `$`, `\nope`, `é`, `日`,
		`A`, `-->`, `-.->`, `|`, `[`, `]`, `{`, `B`, `\n`, "\n", `->>`, `:`, `;`, `"`, `graph TD`, `sequenceDiagram`,
	})
	termtest.Check(t, func(rt *rapid.T) {
		parts := rapid.SliceOfN(frag, 0, 30).Draw(rt, "parts")
		src := strings.Join(parts, "")
		width := rapid.IntRange(1, 60).Draw(rt, "width")
		check := func(name string, lines []string, ok bool) {
			if !ok {
				return
			}
			for _, l := range lines {
				if render.Width(l) > width {
					rt.Fatalf("%s: line %q wider than %d for %q", name, l, width, src)
				}
			}
		}
		l1, ok1 := RenderMathBlock(src, width, plainProfile)
		l2, ok2 := RenderMathBlock(src, width, plainProfile)
		if ok1 != ok2 || strings.Join(l1, "\n") != strings.Join(l2, "\n") {
			rt.Fatalf("not deterministic for %q", src)
		}
		check("math", l1, ok1)
		for _, d := range []string{src, "graph TD\n" + src, "graph LR\n" + src, "sequenceDiagram\n" + src} {
			f, okf := RenderFlow(d, width, plainProfile)
			check("flow", f, okf)
			s, oks := RenderSequence(d, width, plainProfile)
			check("seq", s, oks)
		}
		mw := max(width, 12) // the ordinary code block needs this much
		for _, l := range RenderMarkdown("$"+src+"$ text\n\n```latex\n"+src+"\n```\n\n$$\n"+src+"\n$$", mw, plainProfile) {
			if render.Width(l) > mw {
				rt.Fatalf("markdown: line %q wider than %d for %q", l, mw, src)
			}
		}
	})
}
