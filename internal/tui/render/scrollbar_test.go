package render

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"pgregory.net/rapid"
)

func TestScrollThumbEnds(t *testing.T) {
	// 100 rows of content, 20 in view, track 20: size 4, top at 0, bottom at 16.
	if pos, size := ScrollThumb(100, 20, 0, 20); pos != 0 || size != 4 {
		t.Fatalf("top: pos=%d size=%d", pos, size)
	}
	if pos, size := ScrollThumb(100, 20, 80, 20); pos != 16 || size != 4 {
		t.Fatalf("bottom: pos=%d size=%d", pos, size)
	}
	if _, size := ScrollThumb(20, 20, 0, 20); size != 0 {
		t.Fatalf("content fits: size=%d", size)
	}
	if _, size := ScrollThumb(10000, 5, 0, 5); size != 1 {
		t.Fatalf("minimum size: %d", size)
	}
}

// Feature: bellu-code-tui, Property 85: Scrollbar geometry stays inside the track
// **Validates: Requirements 22.4, 22.5**
func TestScrollThumbPropertyInsideTrack(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		view := rapid.IntRange(1, 200).Draw(rt, "view")
		total := rapid.IntRange(1, 5000).Draw(rt, "total")
		track := rapid.IntRange(1, 200).Draw(rt, "track")
		last := max(total-view, 0)
		off := rapid.IntRange(-5, last+5).Draw(rt, "off")
		pos, size := ScrollThumb(total, view, off, track)
		if total <= view {
			if size != 0 {
				rt.Fatalf("thumb drawn for fitting content: %d", size)
			}
			return
		}
		if size < 1 || size > track || pos < 0 || pos > track-size {
			rt.Fatalf("outside track: total=%d view=%d off=%d track=%d pos=%d size=%d", total, view, off, track, pos, size)
		}
		if p0, _ := ScrollThumb(total, view, 0, track); p0 != 0 {
			rt.Fatalf("offset 0 gives pos %d", p0)
		}
		if p1, s1 := ScrollThumb(total, view, last, track); p1 != track-s1 {
			rt.Fatalf("last offset gives pos %d size %d track %d", p1, s1, track)
		}
		prev := -1
		for o := 0; o <= last; o++ {
			p, _ := ScrollThumb(total, view, o, track)
			if p < prev {
				rt.Fatalf("pos decreased at offset %d", o)
			}
			prev = p
		}
	})
}

func TestScrollOffsetFollowsThumb(t *testing.T) {
	total, view, track := 200, 20, 20
	if got := ScrollOffset(total, view, track, 0); got != 0 {
		t.Fatalf("pos 0: %d", got)
	}
	_, size := ScrollThumb(total, view, 0, track)
	if got := ScrollOffset(total, view, track, track-size); got != total-view {
		t.Fatalf("last pos: %d", got)
	}
	if got := ScrollOffset(total, view, track, 999); got != total-view {
		t.Fatalf("clamped pos: %d", got)
	}
	if got := ScrollOffset(view, view, track, 3); got != 0 {
		t.Fatalf("fitting content: %d", got)
	}
}

func TestScrollbarCellsGlyphs(t *testing.T) {
	cells := ScrollbarCells(theme.Profile{NoColor: true}, 5, 1, 2)
	got := strings.Join(cells, "")
	if got != "│┃┃││" {
		t.Fatalf("cells %q", got)
	}
	for _, c := range ScrollbarCells(theme.Profile{NoColor: true}, 3, 0, 0) {
		if c != " " {
			t.Fatalf("no thumb must draw blanks, got %q", c)
		}
	}
}

func TestScrollbarCellsUseThemeTokens(t *testing.T) {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	p := theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
	cells := ScrollbarCells(p, 3, 1, 1)
	track, thumb := TokenSGR(p, "border-weak-base"), TokenSGR(p, "text-weak")
	if track == "" || thumb == "" || track == thumb {
		t.Fatalf("tokens: track %q thumb %q", track, thumb)
	}
	if cells[0] != track+ScrollTrack+Reset || cells[1] != thumb+ScrollThumbGlyph+Reset {
		t.Fatalf("cells %q", cells)
	}
}
