package render

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// piece is a fragment with a known display width.
type piece struct {
	text  string
	width int
}

var (
	asciiRunes = []rune("abcXYZ019 .,-_/")
	cjkRunes   = []rune("日本語한国中文あ")
	emojiRunes = []rune("😀🎉🚀🔥")
	combining  = []rune{0x0301, 0x0308, 0x0323, 0x0300}
	ansiSeqs   = []string{"\x1b[0m", "\x1b[1m", "\x1b[38;2;10;20;30m", "\x1b]0;title\x07", "\x1b[7m"}
)

func genPiece() *rapid.Generator[piece] {
	return rapid.Custom(func(t *rapid.T) piece {
		switch rapid.IntRange(0, 4).Draw(t, "kind") {
		case 0:
			return piece{string(rapid.SampledFrom(asciiRunes).Draw(t, "a")), 1}
		case 1:
			return piece{string(rapid.SampledFrom(cjkRunes).Draw(t, "c")), 2}
		case 2:
			return piece{string(rapid.SampledFrom(emojiRunes).Draw(t, "e")), 2}
		case 3:
			// ASCII base plus 1-3 combining marks: still one cell.
			var b strings.Builder
			b.WriteRune(rapid.SampledFrom([]rune("aeiou")).Draw(t, "base"))
			for i, n := 0, rapid.IntRange(1, 3).Draw(t, "n"); i < n; i++ {
				b.WriteRune(rapid.SampledFrom(combining).Draw(t, "m"))
			}
			return piece{b.String(), 1}
		default:
			return piece{rapid.SampledFrom(ansiSeqs).Draw(t, "ansi"), 0}
		}
	})
}

func genText(t *rapid.T) (string, int) {
	ps := rapid.SliceOfN(genPiece(), 0, 60).Draw(t, "pieces")
	var b strings.Builder
	w := 0
	for _, p := range ps {
		b.WriteString(p.text)
		w += p.width
	}
	return b.String(), w
}

// Feature: bellu-code-tui, Property 45: No rendered line exceeds the terminal width
// **Validates: Requirements 14.6**
func TestPropertyLineWidthBounds(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		s, want := genText(t)
		if got := Width(s); got != want {
			t.Fatalf("Width(%q)=%d want %d", s, got, want)
		}
		max := rapid.IntRange(1, 40).Draw(t, "width")
		if got := Width(Truncate(s, max)); got > max {
			t.Fatalf("Truncate(%q,%d) width %d exceeds bound", s, max, got)
		}
		for _, line := range Wrap(s, max) {
			if got := Width(line); got > max {
				t.Fatalf("Wrap(%q,%d) line %q width %d exceeds bound", s, max, line, got)
			}
		}
	})
}
