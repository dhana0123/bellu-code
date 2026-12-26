package render

import (
	"strings"
	"testing"
)

func TestSelectionTextSkipsGutterAndTrimsTrailingSpaces(t *testing.T) {
	g := Grid{
		{Text: "▌ hello world   ", Lead: 2},
		{Text: "▌ second line", Lead: 2},
		{Text: "12  | third |", Lead: 4, Trail: 1},
	}
	got := SelectionText(g, Pos{0, 0}, Pos{2, 20})
	if want := "hello world\nsecond line\n| third"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// A partial first and last row; the order of the ends does not matter.
	got = SelectionText(g, Pos{1, 5}, Pos{0, 4})
	if want := "llo world\nseco"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSelectionTextIgnoresEscapesAndWideCells(t *testing.T) {
	g := Grid{{Text: "\x1b[31mab\x1b[0m界c"}}
	if got := SelectionText(g, Pos{0, 0}, Pos{0, 9}); got != "ab界c" {
		t.Fatalf("got %q", got)
	}
	if got := SelectionText(g, Pos{0, 2}, Pos{0, 3}); got != "界" {
		t.Fatalf("got %q", got)
	}
	if SelectionText(nil, Pos{}, Pos{}) != "" || SelectionText(g, Pos{5, 0}, Pos{9, 0}) != "" {
		t.Fatal("rows outside the grid gave text")
	}
}

func TestDecorationWidth(t *testing.T) {
	for in, want := range map[string]int{"▌ text": 2, "││ x": 3, "│": 1, "plain": 0, "": 0, " ▌ x": 0} {
		if got := DecorationWidth(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

func TestHighlightWrapsTheSpanAndSurvivesEscapes(t *testing.T) {
	got := Highlight("ab\x1b[31mcd\x1b[0mef", 1, 5, "<", ">")
	if want := "a<b\x1b[31m<cd\x1b[0m<e>f"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if Plain(Highlight("abc", 1, 6, "\x1b[7m", "\x1b[27m")) != "abc   " {
		t.Fatal("a short row is not padded to the end of the span")
	}
	if Highlight("abc", 2, 2, "<", ">") != "abc" {
		t.Fatal("an empty span changed the row")
	}
}

func TestCropAndReplaceCell(t *testing.T) {
	s := "\x1b[1mhello\x1b[0m world"
	if got := Crop(s, 2, 8); got != "llo wo" {
		t.Fatalf("crop %q", got)
	}
	got := ReplaceCell(s, 6, func(c string) string { return strings.ToUpper(c) })
	if Plain(got) != "hello World" {
		t.Fatalf("replace %q", Plain(got))
	}
	if Plain(ReplaceCell("ab", 4, func(string) string { return "x" })) != "ab  x" {
		t.Fatal("padding")
	}
}
