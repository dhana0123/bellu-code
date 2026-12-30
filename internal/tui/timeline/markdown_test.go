package timeline

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func mdProfile(t testing.TB) theme.Profile {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	return theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
}

var mdAnsiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func mdStrip(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = mdAnsiRE.ReplaceAllString(l, "")
	}
	return out
}

func TestMarkdownConstructs(t *testing.T) {
	p := mdProfile(t)
	src := "# One\n\n###### Six\n\nsome *em* and **strong** and `code` and [site](https://x.io)\n\n> quoted\n\n" +
		"- a\n  - b\n    - c\n      - d\n        - e\n\n1. x\n2. y\n\n| h1 | h2 |\n|----|----|\n| a | b |\n\n```go\nfunc main() {}\n```\n"
	got := strings.Join(mdStrip(RenderMarkdown(src, 80, p)), "\n")
	for _, want := range []string{"One", "Six", "em and strong and code and site (https://x.io)", "│ quoted",
		"• a", "  ◦ b", "    ▪ c", "      ▫ d", "        ‣ e", "1. x", "2. y", "│ h1", "┌", "func main() {}", "  go"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestMarkdownStyles(t *testing.T) {
	got := RenderMarkdown("**b** *i* `c`", 40, mdProfile(t))[0]
	if !strings.Contains(got, "\x1b[1m") || !strings.Contains(got, "\x1b[3m") || !strings.Contains(got, "38;2;") {
		t.Errorf("styles missing: %q", got)
	}
	nc := theme.Profile{NoColor: true}
	got = RenderMarkdown("`c` [a](u)", 40, nc)[0]
	if strings.Contains(got, "38;") || !strings.Contains(got, "`c`") {
		t.Errorf("NO_COLOR output wrong: %q", got)
	}
}

func TestHighlightTokens(t *testing.T) {
	lines := highlightCode("func f() { return \"s\" } // c", "golang")
	seen := map[theme.Token]bool{}
	for _, r := range lines[0] {
		seen[r.st.tok] = true
	}
	for _, tok := range []theme.Token{"syntax-keyword", "syntax-string", "syntax-comment"} {
		if !seen[tok] {
			t.Errorf("token %s not produced: %v", tok, lines[0])
		}
	}
	if TokenFor(chroma.GenericInserted) != "syntax-diff-add" {
		t.Error("diff add mapping")
	}
}

func TestHighlightLangsMatchWeb(t *testing.T) {
	data, err := os.ReadFile("../../../web/packages/app/src/session/markdown/highlight.ts")
	if err != nil {
		t.Skip("web sources not present")
	}
	block := regexp.MustCompile(`(?s)GRAMMARS[^{]*\{(.*?)\n\};`).FindSubmatch(data)
	if block == nil {
		t.Fatal("GRAMMARS table not found")
	}
	var web []string
	for _, m := range regexp.MustCompile(`(?m)^\s+(\w+): \(\) =>`).FindAllSubmatch(block[1], -1) {
		web = append(web, string(m[1]))
	}
	if strings.Join(web, ",") != strings.Join(HighlightLangs, ",") {
		t.Errorf("language list drifted:\nweb: %v\ngo:  %v", web, HighlightLangs)
	}
}

func TestEveryLangHasLexer(t *testing.T) {
	for _, l := range HighlightLangs {
		if lexerFor(ResolveLang(l)) == nil {
			t.Errorf("no chroma lexer for %s", l)
		}
	}
	if ResolveLang("klingon") != "" || ResolveLang("TS") != "typescript" {
		t.Error("ResolveLang")
	}
}

func TestWidthBound(t *testing.T) {
	p := mdProfile(t)
	src := "# heading words here\n\nlong paragraph with `inline code` and **bold text spanning** lines " + strings.Repeat("word ", 30) +
		"\n\n- item " + strings.Repeat("x", 80) + "\n\n```\n" + strings.Repeat("y", 100) + "\n```\n\n| a | b |\n|--|--|\n| " + strings.Repeat("z ", 30) + " | q |\n"
	for _, w := range []int{10, 24, 80} {
		for _, l := range RenderMarkdown(src, w, p) {
			if render.Width(l) > w {
				t.Errorf("width %d: line %q is %d wide", w, mdStrip([]string{l})[0], render.Width(l))
			}
		}
	}
}

func TestSplitBlocksPartitions(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s := rapid.StringMatching("[a-z#`\\-* 0-9\n]{0,80}").Draw(rt, "s")
		if strings.Join(splitBlocks(s), "") != s {
			rt.Fatalf("blocks do not partition %q", s)
		}
	})
}

func TestStreamEqualsFullRender(t *testing.T) {
	p := mdProfile(t)
	rapid.Check(t, func(rt *rapid.T) {
		parts := rapid.SliceOfN(rapid.SampledFrom([]string{
			"# T\n", "para text ", "\n\n", "- li\n", "  - nested\n", "```go\n", "x := 1\n", "```\n", "> q\n", "**b** ", "\n",
		}), 1, 25).Draw(rt, "parts")
		s := NewMarkdownStream(p)
		s.Streaming = false
		text := ""
		var got []string
		for _, part := range parts {
			text += part
			got = s.Render(text, 30)
		}
		want := RenderMarkdown(text, 30, p)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			rt.Fatalf("stream differs for %q\n got: %q\nwant: %q", text, got, want)
		}
	})
}

func TestStreamParsesOnlyTail(t *testing.T) {
	s := NewMarkdownStream(mdProfile(t))
	var sb strings.Builder
	for i := 0; i < 50; i++ {
		sb.WriteString("para\n\n")
	}
	s.Render(sb.String(), 40)
	before := s.Parsed
	sb.WriteString("more")
	s.Render(sb.String(), 40)
	if d := s.Parsed - before; d > unsettled+1 {
		t.Errorf("parsed %d blocks for one append", d)
	}
}

func TestHealTail(t *testing.T) {
	s := NewMarkdownStream(mdProfile(t))
	got := strings.Join(mdStrip(s.Render("use `abc", 40)), "")
	if got != "use abc" {
		t.Errorf("got %q", got)
	}
	if healTail("```go\nx `y\n") != "```go\nx `y\n" {
		t.Error("open fence must not be healed")
	}
}
