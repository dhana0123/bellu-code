package composer

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 66: Clear then undo restores the Composer text
// **Validates: Requirements 21.41**
func TestPropClearThenUndoRestoresText(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		in := NewInput()
		in.Insert(rapid.StringMatching(`[a-z ]{0,20}`).Draw(t, "pre"))
		if rapid.Bool().Draw(t, "chip") {
			_ = in.InsertChip(Chip{Kind: ChipAttachment, Label: "a.png", Ref: "r1", Mime: "image/png"})
		}
		if rapid.Bool().Draw(t, "paste") {
			_ = in.Paste(strings.Repeat("line\n", 8))
		}
		in.Insert(rapid.StringMatching(`[a-z\n]{0,20}`).Draw(t, "post"))
		text, shown, expanded, chips := in.Text(), in.Display(), in.Expand(), in.Chips()

		changed := in.Clear()
		if changed != (text != "") {
			t.Fatalf("Clear reported %v for text %q", changed, text)
		}
		if in.Text() != "" || len(in.Chips()) != 0 || in.Display() != "" {
			t.Fatalf("not empty after Clear: %q %v", in.Text(), in.Chips())
		}
		if !changed {
			return
		}
		if !in.Undo() {
			t.Fatal("Undo found nothing after Clear")
		}
		if in.Text() != text || in.Display() != shown || in.Expand() != expanded || len(in.Chips()) != len(chips) {
			t.Fatalf("Undo restored %q (%q), want %q (%q)", in.Text(), in.Display(), text, shown)
		}
		if !in.Redo() || in.Text() != "" {
			t.Fatal("Redo does not clear again")
		}
	})
}
