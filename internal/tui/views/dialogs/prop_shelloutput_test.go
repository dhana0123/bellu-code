package dialogs

import (
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 70: Shell output window is a bounded suffix
// **Validates: Requirements 21.70, 21.71**
func TestPropShellOutputWindow(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		d := NewShellOutput(store.State{}, "sh", "make")
		pieces := rapid.SampledFrom([]string{"a", "é", "✓", "😀", "\n", "line of text\n"})
		omittedFirst := rapid.Bool().Draw(rt, "omitted first")
		var all strings.Builder
		var cursor int64
		for i, n := 0, rapid.IntRange(1, 6).Draw(rt, "pages"); i < n; i++ {
			var page strings.Builder
			for j, k := 0, rapid.IntRange(0, 3).Draw(rt, "runs"); j < k; j++ {
				page.WriteString(strings.Repeat(pieces.Draw(rt, "piece"), rapid.IntRange(0, 12000).Draw(rt, "repeat")))
			}
			all.WriteString(page.String())
			cursor += int64(page.Len())
			d.Update(ShellPolled{ID: "sh", Status: "running", Output: page.String(), Cursor: cursor, First: i == 0, Omitted: i == 0 && omittedFirst})

			text, full := d.Text(), all.String()
			if !strings.HasSuffix(full, text) {
				rt.Fatalf("page %d: text of %d bytes is not a suffix of the %d bytes of output", i, len(text), len(full))
			}
			if len(text) > ShellOutputLimit {
				rt.Fatalf("page %d: %d bytes shown, limit %d", i, len(text), ShellOutputLimit)
			}
			if !utf8.ValidString(text) {
				rt.Fatalf("page %d: a character is split", i)
			}
			dropped := len(text) < len(full)
			// The window is as large as the limit allows: only a split
			// character (at most 3 bytes) may be left out beyond it.
			if dropped && len(text) < ShellOutputLimit-3 {
				rt.Fatalf("page %d: window of %d bytes is smaller than needed", i, len(text))
			}
			lines := d.lines(80)
			shown := len(lines) > 0 && strings.Contains(lines[0], OmittedLine)
			if shown != (dropped || omittedFirst) {
				rt.Fatalf("page %d: notice shown=%v with dropped=%v omitted first=%v", i, shown, dropped, omittedFirst)
			}
			if !d.Polling() {
				rt.Fatal("a running shell stopped polling")
			}
		}
	})
}
