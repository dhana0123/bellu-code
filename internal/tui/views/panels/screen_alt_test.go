package panels

import (
	"reflect"
	"strings"
	"testing"
)

func rowsOf(s *screen) []string { return s.Lines(false) }

func TestAlternateScreenIsBlankWithoutScrollbackAndRestores(t *testing.T) {
	s := newScreen(10, 4)
	s.Write([]byte("one\r\ntwo\r\nthree\r\nfour\r\nfive")) // "one" scrolls into the scrollback
	if s.ScrollbackLen() != 1 {
		t.Fatalf("scrollback %d", s.ScrollbackLen())
	}
	before := rowsOf(s)
	r, c := s.r, s.c
	s.Write([]byte("\x1b[?1049h"))
	if !s.Alt() || strings.Join(rowsOf(s), "") != "" {
		t.Fatalf("alternate screen not blank: %q", rowsOf(s))
	}
	s.Write([]byte("\x1b[1;1Hvim\r\n\r\n\r\n\r\n\r\n\r\nmore")) // scrolls the alternate screen
	if s.ScrollbackLen() != 1 {
		t.Fatalf("the alternate screen fed the scrollback: %d", s.ScrollbackLen())
	}
	s.ScrollView(5)
	if s.Scrolled() {
		t.Fatal("the alternate screen scrolled into the scrollback")
	}
	s.Write([]byte("\x1b[?1049l"))
	if s.Alt() || !reflect.DeepEqual(rowsOf(s), before) || s.r != r || s.c != c || s.ScrollbackLen() != 1 {
		t.Fatalf("not restored: %q cursor %d,%d", rowsOf(s), s.r, s.c)
	}
}

func TestCursorAddressing(t *testing.T) {
	s := newScreen(20, 6)
	s.Write([]byte("\x1b[?1049h\x1b[3;5HX\x1b[2dY\x1b[10GZ\x1b[H0\x1b[6;99H9"))
	at := func(r, c int) rune { return s.grid[r][c].ch }
	if at(2, 4) != 'X' || at(1, 5) != 'Y' || at(1, 9) != 'Z' || at(0, 0) != '0' || at(5, 19) != '9' {
		t.Fatalf("rows %q", rowsOf(s))
	}
	s.Write([]byte("\x1b[3;3H\x1b[2A\x1b[3C\x1b[B\x1b[2Da\x1b[2E\x1b[1Fb"))
	if at(1, 3) != 'a' || at(2, 0) != 'b' {
		t.Fatalf("relative moves: %q", rowsOf(s))
	}
}

func fill(s *screen, rows int) {
	for i := 0; i < rows; i++ {
		s.Write([]byte("\x1b[" + string(rune('1'+i)) + ";1H" + string(rune('A'+i))))
	}
}

func TestScrollRegionScrollsOnlyInside(t *testing.T) {
	s := newScreen(6, 5)
	s.Write([]byte("\x1b[?1049h"))
	fill(s, 5) // A B C D E
	s.Write([]byte("\x1b[2;4r"))
	if s.r != 0 || s.c != 0 || s.top != 1 || s.bot != 3 {
		t.Fatalf("region %d-%d cursor %d,%d", s.top, s.bot, s.r, s.c)
	}
	s.Write([]byte("\x1b[4;1H\n")) // linefeed at the region bottom scrolls the region
	if got := strings.Join(rowsOf(s), ""); got != "ACD"+"E" && got != "ACDE" {
		t.Fatalf("rows %q", rowsOf(s))
	}
	s.Write([]byte("\x1b[2;1H\x1bM")) // reverse index at the region top scrolls down
	if got := strings.Join(rowsOf(s), "|"); got != "A||C|D|E" {
		t.Fatalf("after RI %q", got)
	}
	s.Write([]byte("\x1b[S")) // scroll up inside the region
	if got := strings.Join(rowsOf(s), "|"); got != "A|C|D||E" {
		t.Fatalf("after SU %q", got)
	}
	s.Write([]byte("\x1b[T"))
	if got := strings.Join(rowsOf(s), "|"); got != "A||C|D|E" {
		t.Fatalf("after SD %q", got)
	}
	s.Write([]byte("\x1b[r")) // reset the region
	if s.top != 0 || s.bot != 4 {
		t.Fatalf("region not reset: %d-%d", s.top, s.bot)
	}
	s.Write([]byte("\x1b[4;2r")) // top below bottom: ignored
	if s.top != 0 || s.bot != 4 {
		t.Fatalf("invalid region applied: %d-%d", s.top, s.bot)
	}
}

func TestMainScreenRegionFeedsScrollbackOnlyFromRowZero(t *testing.T) {
	s := newScreen(6, 4)
	fill(s, 4)
	s.Write([]byte("\x1b[2;4r\x1b[4;1H\n"))
	if s.ScrollbackLen() != 0 {
		t.Fatalf("a region below row 0 fed the scrollback: %d", s.ScrollbackLen())
	}
	s.Write([]byte("\x1b[1;3r\x1b[3;1H\n"))
	if s.ScrollbackLen() != 1 {
		t.Fatalf("a region from row 0 must feed the scrollback: %d", s.ScrollbackLen())
	}
}

func TestInsertAndDeleteLinesAndCharacters(t *testing.T) {
	s := newScreen(8, 5)
	s.Write([]byte("\x1b[?1049h"))
	fill(s, 5)
	s.Write([]byte("\x1b[2;4r\x1b[2;1H\x1b[L")) // IL inside the region: C moves down, D is pushed out of it
	if got := strings.Join(rowsOf(s), "|"); got != "A||B|C|E" {
		t.Fatalf("IL %q", got)
	}
	s.Write([]byte("\x1b[M\x1b[M")) // DL twice
	if got := strings.Join(rowsOf(s), "|"); got != "A|C|||E" {
		t.Fatalf("DL %q", got)
	}
	s.Write([]byte("\x1b[5;1H\x1b[L")) // outside the region: nothing
	if got := strings.Join(rowsOf(s), "|"); got != "A|C|||E" {
		t.Fatalf("IL outside the region changed rows: %q", got)
	}

	s = newScreen(10, 2)
	s.Write([]byte("abcdefgh\x1b[1;3H\x1b[2@"))
	if got := rowsOf(s)[0]; got != "ab  cdefgh" {
		t.Fatalf("ICH %q", got)
	}
	s.Write([]byte("\x1b[3P"))
	if got := rowsOf(s)[0]; got != "abdefgh" {
		t.Fatalf("DCH %q", got)
	}
	s.Write([]byte("\x1b[1;2H\x1b[3X"))
	if got := rowsOf(s)[0]; got != "a   fgh" {
		t.Fatalf("ECH %q", got)
	}
	s.Write([]byte("\x1b[1;1H\x1b[999P"))
	if got := rowsOf(s)[0]; got != "" {
		t.Fatalf("DCH past the end %q", got)
	}
}

func TestEraseInLineAndDisplay(t *testing.T) {
	mk := func() *screen {
		s := newScreen(6, 3)
		s.Write([]byte("aaaaaa\r\nbbbbbb\r\ncccccc\x1b[2;3H"))
		return s
	}
	cases := map[string][]string{
		"\x1b[K":  {"aaaaaa", "bb", "cccccc"},
		"\x1b[1K": {"aaaaaa", "   bbb", "cccccc"},
		"\x1b[2K": {"aaaaaa", "", "cccccc"},
		"\x1b[J":  {"aaaaaa", "bb", ""},
		"\x1b[1J": {"", "   bbb", "cccccc"},
		"\x1b[2J": {"", "", ""},
	}
	for seq, want := range cases {
		s := mk()
		s.Write([]byte(seq))
		if got := rowsOf(s); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", seq, got, want)
		}
	}
}

func TestPrivateModes(t *testing.T) {
	s := newScreen(5, 3)
	s.Write([]byte("\x1b[?7l12345678")) // no autowrap: the last cell is overwritten
	if got := rowsOf(s); got[0] != "12348" || got[1] != "" {
		t.Fatalf("no autowrap: %q", got)
	}
	s.Write([]byte("\x1b[?7h\r\n12345678"))
	if got := rowsOf(s); got[1] != "12345" || got[2] != "678" {
		t.Fatalf("autowrap: %q", got)
	}
	s.Write([]byte("\x1b[?25l"))
	if s.curVis {
		t.Fatal("cursor still visible")
	}
	st := newTermStyle(bellu(t, 24))
	if strings.Contains(strings.Join(s.render(st, true), ""), "48;2;255;127;94") {
		t.Fatal("hidden cursor drawn")
	}
	s.Write([]byte("\x1b[?25h"))
	if !strings.Contains(strings.Join(s.render(st, true), ""), "48;2;255;127;94") {
		t.Fatal("cursor block not drawn in the primary token")
	}
}

func TestSaveRestoreCursorAndTitle(t *testing.T) {
	s := newScreen(10, 3)
	s.Write([]byte("\x1b[2;4H\x1b7\x1b[1;1H\x1b[31mx\x1b8y"))
	if s.grid[1][3].ch != 'y' || s.grid[1][3].fg.kind != colDefault {
		t.Fatalf("restore: %+v", s.grid[1][3])
	}
	s.Write([]byte("\x1b]0;my shell\x07"))
	if s.title != "my shell" {
		t.Fatalf("title %q", s.title)
	}
	s.Write([]byte("\x1b]2;build\x1b\\"))
	if s.title != "build" {
		t.Fatalf("title %q", s.title)
	}
}

func TestEscapeResetReturnsToMainScreen(t *testing.T) {
	s := newScreen(5, 3)
	s.Write([]byte("hi\x1b[?1049hfull\x1bc"))
	if s.Alt() || strings.Join(rowsOf(s), "") != "" {
		t.Fatalf("reset: alt=%v %q", s.Alt(), rowsOf(s))
	}
}
