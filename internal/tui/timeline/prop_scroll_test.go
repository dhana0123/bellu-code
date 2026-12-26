package timeline

import (
	"fmt"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 12: Scrolling keeps its guarantees
// **Validates: Requirements 4.5, 4.6, 4.7**
func TestProp_ScrollGuarantees(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 20).Draw(t, "rows")
		var ids []string
		var hs []int
		for i := 0; i < n; i++ {
			ids = append(ids, fmt.Sprintf("r%d", i))
			hs = append(hs, rapid.IntRange(1, 12).Draw(t, "h"))
		}
		viewport := rapid.IntRange(1, 30).Draw(t, "viewport")
		l := NewLayout(ids, hs)
		st := store.ScrollState{Pinned: true}

		steps := rapid.IntRange(1, 40).Draw(t, "steps")
		for s := 0; s < steps; s++ {
			switch rapid.IntRange(0, 2).Draw(t, "op") {
			case 0: // scroll action
				a := ScrollAction(rapid.IntRange(int(PageUp), int(Last)).Draw(t, "action"))
				cur := l.Offset(st, viewport)
				hi := maxOffset(l.Total(), viewport)
				half := viewport / 2
				if half < 1 {
					half = 1
				}
				var want int
				switch a {
				case PageUp:
					want = cur - viewport
				case PageDown:
					want = cur + viewport
				case HalfPageUp:
					want = cur - half
				case HalfPageDown:
					want = cur + half
				case First:
					want = 0
				case Last:
					want = hi
				}
				want = clamp(want, 0, hi)
				st = Scroll(l, st, viewport, a)
				got := l.Offset(st, viewport)
				if got != want {
					t.Fatalf("action %d from %d: offset %d, want %d (total %d viewport %d)", a, cur, got, want, l.Total(), viewport)
				}
				if got < 0 || got > hi {
					t.Fatalf("offset %d outside [0,%d]", got, hi)
				}
			case 1: // append rows
				k := rapid.IntRange(1, 3).Draw(t, "appended")
				for i := 0; i < k; i++ {
					ids = append(ids, fmt.Sprintf("r%d", len(ids)))
					hs = append(hs, rapid.IntRange(1, 12).Draw(t, "h"))
				}
				before := l.Offset(st, viewport)
				wasPinned := st.Pinned
				l = NewLayout(ids, hs)
				st = NoteNewContent(st)
				after := l.Offset(st, viewport)
				if wasPinned {
					assertLastVisible(t, l, st, viewport)
				} else {
					if after != before {
						t.Fatalf("first visible line moved %d -> %d on append", before, after)
					}
					if !st.NewBelow {
						t.Fatal("new-content indicator not set while unpinned")
					}
				}
			case 2: // row height change
				i := rapid.IntRange(0, len(ids)-1).Draw(t, "row")
				h := rapid.IntRange(1, 12).Draw(t, "h")
				hs[i] = h
				l.SetHeight(ids[i], h)
				if !st.Pinned {
					// A shrink can clamp the anchored offset; the app re-anchors
					// at the clamped offset on the next scroll or render.
					st = l.StateAt(l.Offset(st, viewport), viewport, st)
				}
				if st.Pinned {
					assertLastVisible(t, l, st, viewport)
				}
			}
			hi := maxOffset(l.Total(), viewport)
			if off := l.Offset(st, viewport); off < 0 || off > hi {
				t.Fatalf("offset %d outside [0,%d]", off, hi)
			}
			if st.Pinned && st.NewBelow {
				t.Fatal("pinned state carries new-content indicator")
			}
			first, last := l.VisibleRange(l.Offset(st, viewport), viewport)
			if first < 0 || last > l.Len() || first > last {
				t.Fatalf("bad visible range [%d,%d) of %d", first, last, l.Len())
			}
		}
	})
}

func assertLastVisible(t *rapid.T, l *Layout, st store.ScrollState, viewport int) {
	t.Helper()
	off := l.Offset(st, viewport)
	lastLine := l.Total() - 1
	if lastLine < off || lastLine >= off+viewport {
		t.Fatalf("last line %d not in viewport [%d,%d)", lastLine, off, off+viewport)
	}
}
