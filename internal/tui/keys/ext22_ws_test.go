package keys

import "testing"

func TestWorkspaceActionsHaveNoDefaultChordAndShowInThePalette(t *testing.T) {
	// The reference TUI binds none of these; they stay in the palette (Requirement 3.1, 3.2).
	for _, a := range []Action{ActWorkingDirectory, ActMoveDraft} {
		if Hidden(a) {
			t.Errorf("%s is hidden from the palette", a)
		}
		for _, b := range Defaults() {
			if b.Action == a && len(b.Seqs) != 0 {
				t.Errorf("%s has default chords %v", a, b.Seqs)
			}
		}
	}
}
