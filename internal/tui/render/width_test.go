package render

import (
	"strings"
	"testing"
	"time"
)

func TestWidth(t *testing.T) {
	cases := map[string]int{
		"":                 0,
		"abc":              3,
		"日本":               4,
		"😀":                2,
		"e\u0301":          1,
		"\x1b[1mhi\x1b[0m": 2,
		"👨‍👩‍👧":            2,
	}
	for in, want := range cases {
		if got := Width(in); got != want {
			t.Errorf("Width(%q)=%d want %d", in, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("hello", 10); got != "hello" {
		t.Fatalf("got %q", got)
	}
	if got := Truncate("hello world", 6); got != "hello…" {
		t.Fatalf("got %q", got)
	}
	if got := Truncate("日本語です", 6); Width(got) > 6 {
		t.Fatalf("too wide: %q", got)
	}
	if got := Truncate("abc", 0); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestWrap(t *testing.T) {
	lines := Wrap("the quick brown fox\njumps", 10)
	want := []string{"the quick", "brown fox", "jumps"}
	if len(lines) != len(want) {
		t.Fatalf("got %q", lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("got %q", lines)
		}
	}
	for _, l := range Wrap("日本語日本語日本語 averyveryverylongwordhere 😀😀😀", 7) {
		if Width(l) > 7 {
			t.Errorf("line %q width %d", l, Width(l))
		}
	}
}

func TestSpinnerAndRect(t *testing.T) {
	if SpinnerFrame(0) != SpinnerFrames[0] || SpinnerFrame(100*time.Millisecond) != SpinnerFrames[1] {
		t.Fatal("spinner frames")
	}
	top, rest := NewRect(0, 0, 80, 24).SplitTop(3)
	if top.H != 3 || rest.Y != 3 || rest.H != 21 {
		t.Fatalf("%+v %+v", top, rest)
	}
	if c := NewRect(0, 0, 10, 10).Center(4, 2); c != (Rect{3, 4, 4, 2}) {
		t.Fatalf("%+v", c)
	}
	if MoveTo(2, 3) != "\x1b[2;3H" || FG(1, 2, 3) != "\x1b[38;2;1;2;3m" {
		t.Fatal("ansi")
	}
}

func TestWrapClusterWiderThanLine(t *testing.T) {
	got := Wrap("日", 1)
	if len(got) != 1 || got[0] != Ellipsis {
		t.Fatalf("Wrap(日,1)=%q want [%q]", got, Ellipsis)
	}
	got = Wrap("a\x1b[1m日\x1b[0mb", 1)
	want := []string{"a\x1b[1m", "…\x1b[0m", "b"}
	if len(got) != len(want) {
		t.Fatalf("got %q want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

func TestChunksKeepsEveryCharacterWithinWidth(t *testing.T) {
	got := Chunks("abcdefghij", 4)
	if len(got) != 3 || got[0] != "abcd" || got[1] != "efgh" || got[2] != "ij" {
		t.Fatalf("Chunks = %q", got)
	}
	if got := Chunks("", 4); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty = %q", got)
	}
	// A wide cluster never straddles a piece.
	for _, c := range Chunks("a世b世c", 3) {
		if Width(c) > 3 {
			t.Fatalf("piece %q is wider than 3", c)
		}
	}
	if strings.Join(Chunks("  x  y  ", 3), "") != "  x  y  " {
		t.Fatal("spaces lost")
	}
}
