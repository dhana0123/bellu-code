package render

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 75: Selected text excludes decoration
// **Validates: Requirements 21.90, 21.91**
func TestPropSelectionTextExcludesDecoration(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 7).Draw(t, "rows")
		var g Grid
		var cells [][]byte // the content cells of each row, without decoration
		var offs []int     // the column of the first content cell
		for i := 0; i < n; i++ {
			lead := rapid.IntRange(0, 5).Draw(t, "lead")
			trail := rapid.IntRange(0, 3).Draw(t, "trail")
			body := rapid.StringMatching(`[a-z]{0,8}( {1,3}[a-z]{1,5}){0,2} {0,3}`).Draw(t, "body")
			text := strings.Repeat("#", lead) + body + strings.Repeat("|", trail)
			if rapid.Bool().Draw(t, "styled") {
				text = "\x1b[31m" + text + "\x1b[0m"
			}
			g = append(g, GridRow{Text: text, Lead: lead, Trail: trail})
			cells = append(cells, []byte(body))
			offs = append(offs, lead)
		}
		from := Pos{rapid.IntRange(-1, n).Draw(t, "r0"), rapid.IntRange(0, 25).Draw(t, "c0")}
		to := Pos{rapid.IntRange(-1, n).Draw(t, "r1"), rapid.IntRange(0, 25).Draw(t, "c1")}
		got := SelectionText(g, from, to)

		// The model: the rows inside the selection, each cut to its columns.
		a, b := from, to
		if b.Row < a.Row || (b.Row == a.Row && b.Col < a.Col) {
			a, b = b, a
		}
		var lines []string
		for r := max(a.Row, 0); r <= min(b.Row, n-1); r++ {
			lo, hi := 0, 1<<30
			if r == a.Row {
				lo = a.Col
			}
			if r == b.Row {
				hi = b.Col + 1
			}
			var sb strings.Builder
			for i, c := range cells[r] {
				if col := offs[r] + i; col >= lo && col < hi {
					sb.WriteByte(c)
				}
			}
			lines = append(lines, strings.TrimRight(sb.String(), " "))
		}
		if want := strings.Join(lines, "\n"); got != want {
			t.Fatalf("grid %+v from %v to %v: got %q, want %q", g, from, to, got, want)
		}
		if strings.ContainsAny(got, "#|\x1b") {
			t.Fatalf("decoration in %q", got)
		}
		for _, l := range strings.Split(got, "\n") {
			if strings.HasSuffix(l, " ") {
				t.Fatalf("trailing space in line %q of %q", l, got)
			}
		}
	})
}
