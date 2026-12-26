package timeline

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// isolate empties the hook registries for one test and restores them.
func isolate(t *testing.T) {
	t.Helper()
	post.mu.Lock()
	p := post.list
	post.list = nil
	post.mu.Unlock()
	mdReg.mu.Lock()
	b, in := mdReg.blocks, mdReg.inlines
	mdReg.blocks, mdReg.inlines = map[string]CodeBlockRenderer{}, nil
	mdReg.mu.Unlock()
	rowRenderers.mu.Lock()
	rm, ld := rowRenderers.m, rowRenderers.ld
	rowRenderers.m, rowRenderers.ld = map[RowKind]RowRenderer{}, nil
	rowRenderers.mu.Unlock()
	t.Cleanup(func() {
		post.mu.Lock()
		post.list = p
		post.mu.Unlock()
		mdReg.mu.Lock()
		mdReg.blocks, mdReg.inlines = b, in
		mdReg.mu.Unlock()
		rowRenderers.mu.Lock()
		rowRenderers.m, rowRenderers.ld = rm, ld
		rowRenderers.mu.Unlock()
	})
}

func twoMsgs() []*store.MessageState {
	return []*store.MessageState{
		msg("u", "user", "t", part("p1", "text", `{"text":"hi"}`)),
		msg("a", "assistant", "t", part("p2", "text", `{"text":"yo"}`)),
	}
}

func TestPostRowsRunInPriorityOrderWithContext(t *testing.T) {
	isolate(t)
	base := BuildRows(twoMsgs(), RowOpts{})
	var seen RowCtx
	RegisterPostRowsPriority(5, func(rows []Row, ctx RowCtx) []Row {
		return append(rows, Row{Kind: "late", ID: "late"})
	})
	RegisterPostRows(func(rows []Row, ctx RowCtx) []Row {
		seen = ctx
		return append(append([]Row(nil), rows...), Row{Kind: "early", ID: "early"})
	})
	st := store.NewState()
	rows := BuildRows(twoMsgs(), RowOpts{SessionID: "s1", State: &st})
	if len(rows) != len(base)+2 || rows[len(rows)-2].ID != "early" || rows[len(rows)-1].ID != "late" {
		t.Fatalf("rows %v", kinds(rows))
	}
	if seen.SessionID != "s1" || seen.State != &st || len(seen.Messages) != 2 {
		t.Fatalf("ctx %+v", seen)
	}
}

func TestPostRowsPanicKeepsRows(t *testing.T) {
	isolate(t)
	RegisterPostRows(func(rows []Row, ctx RowCtx) []Row { panic("boom") })
	if got := BuildRows(twoMsgs(), RowOpts{}); len(got) != 2 {
		t.Fatalf("rows %v", kinds(got))
	}
}

func TestNoHooksLeavesRowsAndMarkdownUnchanged(t *testing.T) {
	isolate(t)
	src := "hello `code` **bold** $x$\n\n```latex\nx\n```\n\n$$\nx\n$$\n"
	want := RenderMarkdown(src, 40, theme.Profile{NoColor: true})
	for _, l := range want {
		if strings.Contains(l, "<<") {
			t.Fatal("unexpected")
		}
	}
	if len(want) == 0 {
		t.Fatal("no output")
	}
}

func TestRowRendererAndLineDecorator(t *testing.T) {
	isolate(t)
	RegisterRowRenderer("footer", func(row Row, ctx RowRenderCtx) []string { return []string{"F:" + row.Text} })
	RegisterLineDecorator(func(row Row, ctx RowRenderCtx, lines []string) []string {
		return append(lines, "+")
	})
	got, ok := RenderRegistered(Row{Kind: "footer", Text: "x"}, RowRenderCtx{Width: 10})
	if !ok || got[0] != "F:x" {
		t.Fatalf("%v %v", got, ok)
	}
	if _, ok := RenderRegistered(Row{Kind: RowUser}, RowRenderCtx{}); ok {
		t.Fatal("built-in kind has no registered renderer")
	}
	if out := DecorateLines(Row{}, RowRenderCtx{}, []string{"a"}); len(out) != 2 {
		t.Fatalf("%v", out)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("registering a built-in kind must panic")
		}
	}()
	RegisterRowRenderer(RowUser, func(Row, RowRenderCtx) []string { return nil })
}

func TestCodeBlockRendererHook(t *testing.T) {
	isolate(t)
	var open []bool
	RegisterCodeBlockRenderer("demo", func(ctx CodeBlockCtx) ([]string, bool) {
		open = append(open, ctx.Open)
		if ctx.Source == "bad" {
			return nil, false
		}
		return []string{"[" + ctx.Source + "]"}, true
	})
	p := theme.Profile{NoColor: true}
	got := RenderMarkdown("```demo\nhello\n```\n", 20, p)
	if len(got) != 1 || got[0] != "[hello]" {
		t.Fatalf("%q", got)
	}
	if got := RenderMarkdown("```demo\nbad\n```\n", 20, p); len(got) < 2 || !strings.Contains(got[1], "bad") {
		t.Fatalf("fallback to the code block: %q", got)
	}
	// Too wide: falls back.
	RegisterCodeBlockRenderer("wide", func(CodeBlockCtx) ([]string, bool) { return []string{strings.Repeat("x", 50)}, true })
	for _, l := range RenderMarkdown("```wide\nq\n```\n", 20, p) {
		if len(l) > 20 {
			t.Fatalf("line too wide: %q", l)
		}
	}
	// Streaming: an unclosed fence reports Open.
	s := NewMarkdownStream(p)
	open = nil
	s.Render("```demo\nhel", 20)
	if len(open) == 0 || !open[len(open)-1] {
		t.Fatalf("open flags %v", open)
	}
	// A panicking renderer falls back.
	RegisterCodeBlockRenderer("boom", func(CodeBlockCtx) ([]string, bool) { panic("x") })
	if got := RenderMarkdown("```boom\nq\n```\n", 20, p); len(got) == 0 {
		t.Fatal("no fallback")
	}
}

func TestDollarBlockHook(t *testing.T) {
	isolate(t)
	var got []string
	RegisterCodeBlockRenderer("$$", func(ctx CodeBlockCtx) ([]string, bool) {
		got = append(got, ctx.Source)
		return []string{"M(" + ctx.Source + ")"}, true
	})
	out := RenderMarkdown("before\n\n$$\nx^2\n$$\n\nafter", 30, theme.Profile{NoColor: true})
	if strings.Join(out, "|") != "before||M(x^2)||after" {
		t.Fatalf("%q", out)
	}
	if out := RenderMarkdown("$$ a+b $$", 30, theme.Profile{NoColor: true}); out[0] != "M(a+b)" {
		t.Fatalf("%q", out)
	}
}

func TestInlineHook(t *testing.T) {
	isolate(t)
	RegisterInlineHook(func(ctx InlineCtx, spans []InlineSpan) []InlineSpan {
		var out []InlineSpan
		for _, s := range spans {
			if s.Code || !strings.Contains(s.Text, "@@") {
				out = append(out, s)
				continue
			}
			a, b, _ := strings.Cut(s.Text, "@@")
			s1, s2 := s, s
			s1.Text, s2.Text, s2.Underline = a, "LINK"+b, true
			out = append(out, s1, s2)
		}
		return out
	})
	got := RenderMarkdown("see @@now `@@code`", 40, theme.Profile{NoColor: true})
	if len(got) != 1 || !strings.Contains(got[0], "LINKnow") || !strings.Contains(got[0], "@@code") {
		t.Fatalf("%q", got)
	}
}
