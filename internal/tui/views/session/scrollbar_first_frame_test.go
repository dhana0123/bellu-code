package session

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func scrollbarMessages(n int) []wire.MessageWithParts {
	var out []wire.MessageWithParts
	for i := 1; i <= n; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		out = append(out, textMsg(fmt.Sprintf("m%d", i), "s1", role, int64(i), fmt.Sprintf("line number %d", i)))
	}
	return out
}

// The first frame of a session already shows the Scrollbar when the content is
// taller than the Timeline, without a second event to compute the layout
// (Requirement 22.5).
func TestScrollbarShowsOnTheFirstFrameWhenContentExceedsTheViewport(t *testing.T) {
	r := newRigPrefs(t, 100, 20, map[string]any{prefs.KeyScrollbar: true}, scrollbarMessages(30)...)
	if s := r.screen(); !strings.Contains(s, render.ScrollThumbGlyph) {
		t.Fatalf("no scrollbar thumb on the first frame:\n%s", s)
	}
}

func TestScrollbarIsAbsentOnTheFirstFrameWhenContentFits(t *testing.T) {
	r := newRigPrefs(t, 100, 30, map[string]any{prefs.KeyScrollbar: true}, scrollbarMessages(2)...)
	s := r.screen()
	if i := strings.Index(s, "╭"); i >= 0 {
		s = s[:i] // the Composer box edges are not the scrollbar
	}
	if strings.Contains(s, render.ScrollThumbGlyph) || strings.Contains(s, render.ScrollTrack) {
		t.Fatalf("scrollbar on content that fits:\n%s", s)
	}
}
