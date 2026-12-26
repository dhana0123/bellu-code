package dialogs

import (
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Feature: bellu-code-tui, Property 93: Gallery navigation stays in range
// **Validates: Requirements 22.18, 22.19**
func TestPropGalleryHoldsMediaPartsInOrderAndNavigatesInRange(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		var msgs [][]store.PartState
		var want []string
		for m, nm := 0, rapid.IntRange(0, 4).Draw(t, "messages"); m < nm; m++ {
			var parts []store.PartState
			for p, np := 0, rapid.IntRange(0, 4).Draw(t, "parts"); p < np; p++ {
				kind := rapid.SampledFrom([]string{"attachment", "file", "text", "reasoning", "tool"}).Draw(t, "type")
				name := "n" + strconv.Itoa(m) + "_" + strconv.Itoa(p)
				switch kind {
				case "attachment":
					parts = append(parts, mediaPartOf(kind, map[string]string{"mime": "image/png", "name": name}))
					want = append(want, name)
				case "file":
					parts = append(parts, mediaPartOf(kind, map[string]string{"mime": "text/plain", "filename": name}))
					want = append(want, name)
				default:
					parts = append(parts, store.PartState{Part: wire.Part{Type: kind}})
				}
			}
			msgs = append(msgs, parts)
		}
		items := GalleryItems(mediaState(msgs...), "s1")
		if len(items) != len(want) {
			t.Fatalf("%d items, want %d", len(items), len(want))
		}
		for i := range want {
			if items[i].Name != want[i] {
				t.Fatalf("item %d is %q, want %q (message order)", i, items[i].Name, want[i])
			}
		}

		g := NewGallery("s1", items, false)
		n := len(want)
		keys := []string{"left", "right", "h", "l", "tab", "shift+tab"}
		for _, key := range rapid.SliceOfN(rapid.SampledFrom(keys), 0, 40).Draw(t, "keys") {
			g.Key(k(key))
			if i := g.Index(); (n > 0 && (i < 0 || i >= n)) || (n == 0 && i != 0) {
				t.Fatalf("index %d of %d after %q", i, n, key)
			}
		}
		start := g.Index()
		for range n {
			g.Next()
		}
		if g.Index() != start {
			t.Fatalf("%d next presses moved %d to %d", n, start, g.Index())
		}
		for range n {
			g.Prev()
		}
		if g.Index() != start {
			t.Fatalf("%d previous presses moved %d to %d", n, start, g.Index())
		}
	})
}
