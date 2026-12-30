package tools

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// The edit row wraps a long diff line when DiffWrap is on and cuts it when off
// (Requirement 21.123).
func TestEditRowDiffWrapFollowsContext(t *testing.T) {
	long := strings.Repeat("0123456789", 8)
	v := view(t, "edit", "completed", map[string]any{"path": "a.go", "oldString": "old", "newString": long}, nil)
	off := strip(Render(v, RenderCtx{Width: 50, Profile: plainProfile, Expanded: true}))
	on := strip(Render(v, RenderCtx{Width: 50, Profile: plainProfile, DiffWrap: true, Expanded: true}))
	if strings.Contains(strings.ReplaceAll(off, "\n", ""), long) || !strings.Contains(off, render.Ellipsis) {
		t.Fatalf("wrap off must cut the line:\n%s", off)
	}
	lines := strings.Split(on, "\n")
	var joined strings.Builder
	for _, l := range lines {
		if render.Width(l) > 50 {
			t.Fatalf("row wider than 50: %q", l)
		}
		if i := strings.IndexAny(l, "0123456789"); i >= 0 && !strings.HasPrefix(l, "←") {
			joined.WriteString(strings.TrimSpace(l[i:]))
		}
	}
	if !strings.Contains(joined.String(), long) {
		t.Fatalf("wrap on lost text:\n%s", on)
	}
	if strings.Contains(on, render.Ellipsis) {
		t.Fatalf("wrap on must not cut:\n%s", on)
	}
	if len(lines) <= len(strings.Split(off, "\n")) {
		t.Fatalf("wrapped rows should add lines:\n%s", on)
	}
}
