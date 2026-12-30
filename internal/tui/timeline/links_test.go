package timeline

import (
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func TestDetectLinksTrimsTrailingPunctuationAndRejectsBadURLs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"open https://example.com/a, then", []string{"https://example.com/a"}},
		{"(see https://example.com/a)", []string{"https://example.com/a"}},
		{"is it https://example.com/a?!", []string{"https://example.com/a"}},
		{"[x](https://example.com/a).", []string{"https://example.com/a"}},
		{"a http://localhost:8080/x; b", []string{"http://localhost:8080/x"}},
		{"<https://example.com/a>", []string{"https://example.com/a"}},
		{"say \"https://example.com/a\" now", []string{"https://example.com/a"}},
		{"https://example.com/a`b", []string{"https://example.com/a"}},
		{"https:// nothing", nil},
		{"ftp://example.com/a", nil},
		{"http://", nil},
	}
	for _, c := range cases {
		var got []string
		for _, s := range DetectLinks(c.in, false) {
			got = append(got, s.Target)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: got %v, want %v", c.in, got, c.want)
		}
	}
}

func TestDetectLinksSessionsAndCode(t *testing.T) {
	got := DetectLinks("go to ses_abc123 or xses_nope or https://x.io/ses_inner", false)
	if len(got) != 2 || got[0].Kind != LinkSession || got[0].Target != "ses_abc123" || got[1].Kind != LinkURL {
		t.Fatalf("spans %+v", got)
	}
	if DetectLinks("https://example.com ses_abc", true) != nil {
		t.Fatal("a link inside code")
	}
}

func TestInlineHookUnderlinesLinksOutsideCodeOnly(t *testing.T) {
	SetSessionKnown(func(id string) bool { return id == "ses_known" })
	t.Cleanup(func() { SetSessionKnown(nil) })
	out := linkInline(InlineCtx{}, []InlineSpan{
		{Text: "a https://e.com/x b ses_known ses_other "},
		{Text: "https://code.io", Code: true},
	})
	var under, plain []string
	for _, s := range out {
		if s.Underline {
			if s.Token != "info" {
				t.Errorf("link token %q", s.Token)
			}
			under = append(under, s.Text)
		} else {
			plain = append(plain, s.Text)
		}
	}
	if strings.Join(under, "|") != "https://e.com/x|ses_known" {
		t.Fatalf("underlined %v", under)
	}
	if strings.Join(plain, "") != "a  b  ses_other https://code.io" {
		t.Fatalf("plain %q", strings.Join(plain, ""))
	}
}

func TestInlineHookFindsAnAddressSplitOverSpans(t *testing.T) {
	out := linkInline(InlineCtx{}, []InlineSpan{{Text: "see https://exa"}, {Text: "mple.com/p now", Bold: true}})
	var link strings.Builder
	for _, s := range out {
		if s.Underline {
			link.WriteString(s.Text)
		}
	}
	if link.String() != "https://example.com/p" {
		t.Fatalf("link %q", link.String())
	}
}

// wrappedLines renders text through the Markdown renderer, as the Timeline does.
func wrappedLines(t testing.TB, src string, width int) []string {
	t.Helper()
	return RenderMarkdown(src, width, mdProfile(t))
}

func TestWrappedURLResolvesToTheSameTargetFromEveryCell(t *testing.T) {
	const url = "https://example.com/a/very/long/path/that/must/wrap/over/lines?x=1&y=2"
	for _, w := range []int{12, 17, 24, 40} {
		lines := wrappedLines(t, "see "+url+" ok", w)
		cells := 0
		for row, l := range lines {
			for _, c := range parseCells(l) {
				lc, ok := LinkAt(lines, w, row, c.col)
				if !c.ul {
					if ok {
						t.Fatalf("w=%d: plain cell (%d,%d) is a link", w, row, c.col)
					}
					continue
				}
				cells++
				if !ok || lc.Target != url || lc.Kind != LinkURL {
					t.Fatalf("w=%d: cell (%d,%d) -> %+v ok=%v\n%q", w, row, c.col, lc, ok, lines)
				}
			}
		}
		if cells != utf8.RuneCountInString(url) {
			t.Fatalf("w=%d: %d link cells, want %d", w, cells, utf8.RuneCountInString(url))
		}
	}
}

func TestTwoShortURLsOnSeparateRowsStaySeparate(t *testing.T) {
	lines := wrappedLines(t, "https://a.io/x\n\nhttps://b.io/y", 60)
	m := LinkMap(lines, 60)
	if len(m) != 2 || m[0].Target != "https://a.io/x" || m[1].Target != "https://b.io/y" {
		t.Fatalf("map %+v", m)
	}
}

func TestLinkDecoratorAddsOSC8OnlyWhereSupported(t *testing.T) {
	lines := wrappedLines(t, "go https://example.com/q now", 40)
	old := Hyperlinks
	t.Cleanup(func() { Hyperlinks = old })
	Hyperlinks = false
	if got := linkDecorator(Row{}, RowRenderCtx{Width: 40}, lines); strings.Join(got, "") != strings.Join(lines, "") {
		t.Fatal("rows changed while hyperlinks are off")
	}
	Hyperlinks = true
	got := linkDecorator(Row{}, RowRenderCtx{Width: 40}, lines)
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "\x1b]8;;https://example.com/q\x1b\\") || !strings.Contains(joined, "\x1b]8;;\x1b\\") {
		t.Fatalf("no OSC 8: %q", joined)
	}
	for i := range got {
		if render.Width(got[i]) != render.Width(lines[i]) {
			t.Fatalf("OSC 8 changed the width of row %d", i)
		}
	}
	if m := LinkMap(got, 40); len(m) != 1 || m[0].Target != "https://example.com/q" {
		t.Fatalf("map after decoration %+v", m)
	}
}

func TestHyperlinkSupportFromEnvironment(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for i, c := range []struct {
		env  func(string) string
		want bool
	}{
		{env("TERM_PROGRAM", "WezTerm"), true},
		{env("TERM", "xterm-kitty"), true},
		{env("VTE_VERSION", "6800"), true},
		{env("VTE_VERSION", "0"), false},
		{env("TERM", "xterm-256color"), false},
		{env("TERM_PROGRAM", "iTerm.app", "TMUX", "/tmp/x"), false},
		{env("TERM", "xterm-256color", "BELLU_TUI_HYPERLINKS", "1"), true},
		{env("TERM_PROGRAM", "WezTerm", "BELLU_TUI_HYPERLINKS", "0"), false},
	} {
		if got := HyperlinkSupport(c.env); got != c.want {
			t.Errorf("case %d: got %v", i, got)
		}
	}
}

// Feature: bellu-code-tui, Property 83: Link detection finds valid addresses only and maps wrapped cells
// **Validates: Requirements 22.30, 22.31, 22.32**
func TestPropertyLinkDetection(t *testing.T) {
	prof := mdProfile(t)
	termtest.Check(t, func(t *rapid.T) {
		words := rapid.SliceOfN(rapid.SampledFrom([]string{
			"see", "https://example.com/a/b", "http://x.io/p?q=1.", "(https://a.b/c)", "ses_abc9", "xses_no",
			"https://", "`code`", "text,", "<https://no.io>", "ses_", "https://h.io/ses_in]",
		}), 0, 12).Draw(t, "words")
		line := strings.Join(words, " ")
		spans := DetectLinks(line, false)
		prev := 0
		for _, s := range spans {
			if s.Start < prev || s.End <= s.Start || s.End > len(line) {
				t.Fatalf("span %+v outside or overlapping in %q", s, line)
			}
			prev = s.End
			switch s.Kind {
			case LinkURL:
				if !validURL(s.Target) || strings.ContainsAny(s.Target[len(s.Target)-1:], "),.;:!?]") || line[s.Start:s.End] != s.Target {
					t.Fatalf("bad url span %+v in %q", s, line)
				}
			case LinkSession:
				if !strings.HasPrefix(s.Target, "ses_") || len(s.Target) == 4 {
					t.Fatalf("bad session span %+v", s)
				}
			}
		}
		if DetectLinks(line, true) != nil {
			t.Fatal("link in code")
		}
		w := rapid.IntRange(10, 50).Draw(t, "width")
		lines := RenderMarkdown(line, w, prof)
		for row, l := range lines {
			for _, c := range parseCells(l) {
				if lc, ok := LinkAt(lines, w, row, c.col); ok {
					for _, c2 := range parseCells(lines[lc.Row]) {
						if c2.col >= lc.Col0 && c2.col < lc.Col1 {
							if got, _ := LinkAt(lines, w, lc.Row, c2.col); got.Target != lc.Target {
								t.Fatalf("cells of one span resolve to different targets: %+v vs %+v", got, lc)
							}
						}
					}
				}
			}
		}
	})
}
