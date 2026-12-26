package composer

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 17: List filters return only matching entries, capped, with an empty state
// **Validates: Requirements 5.4, 5.6, 9.2, 10.4**
func TestLfFilterProperty(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[abAB_-]{0,6}`)
		items := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) Item {
			return Item{Name: name.Draw(t, "name"), Kind: "command"}
		}), 0, 120).Draw(t, "items")
		query := rapid.StringMatching(`[abAB_-]{0,3}`).Draw(t, "query")
		q := strings.ToLower(query)

		var pre, rest []string
		for _, it := range items {
			n := strings.ToLower(it.Name)
			if strings.HasPrefix(n, q) {
				pre = append(pre, it.Name)
			} else if strings.Contains(n, q) {
				rest = append(rest, it.Name)
			}
		}
		total := len(pre) + len(rest)

		got := Filter(items, query, PopupLimit)
		if len(got) > PopupLimit {
			t.Fatalf("got %d entries, cap is %d", len(got), PopupLimit)
		}
		if want := min(total, PopupLimit); len(got) != want {
			t.Fatalf("got %d entries, want %d", len(got), want)
		}
		seenOther := false
		for _, it := range got {
			n := strings.ToLower(it.Name)
			if !strings.Contains(n, q) {
				t.Fatalf("%q does not contain %q", it.Name, query)
			}
			if strings.HasPrefix(n, q) {
				if seenOther {
					t.Fatalf("prefix match %q after a non-prefix match", it.Name)
				}
			} else {
				seenOther = true
			}
		}

		// The popup shows an empty-state row exactly when nothing matches.
		p := NewPopup(SlashPopup)
		p.SetItems(items)
		text := "/" + query
		if !p.Update(text, len(split(text))) {
			t.Fatalf("popup closed for %q", text)
		}
		rows, empty := p.Rows()
		if empty != (total == 0) {
			t.Fatalf("empty=%v with %d matches", empty, total)
		}
		if empty && (len(rows) != 1 || rows[0].Name != EmptyRowText) {
			t.Fatalf("bad empty-state rows: %+v", rows)
		}
		if !empty && len(rows) != len(got) {
			t.Fatalf("popup rows %d, filter %d", len(rows), len(got))
		}
	})
}
