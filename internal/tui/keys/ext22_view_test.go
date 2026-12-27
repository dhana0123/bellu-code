package keys

import "testing"

func TestView22ActionsAreRegisteredWithoutDefaultChords(t *testing.T) {
	// The reference TUI binds none of these; they are reachable from the
	// Command_Palette and the Settings_Dialog (Requirement 3.1, 3.2).
	want := map[Action]string{
		ActVerbosityCycle: "", ActToggleScrollbar: "", ActSubmitScrollToggle: "",
		ActToggleCompaction: "", ActToggleActivity: "",
	}
	n := map[Action]int{}
	for _, b := range Defaults() {
		if _, ok := want[b.Action]; ok {
			if len(b.Seqs) != 0 {
				t.Errorf("%s has default chords %v", b.Action, b.Seqs)
			}
			n[b.Action]++
			if b.Ctx != CtxSession {
				t.Errorf("%s bound in %s", b.Action, b.Ctx)
			}
		}
	}
	for a := range want {
		if n[a] != 1 {
			t.Errorf("%s has %d bindings", a, n[a])
		}
	}
}

func TestSetTitleChangesThePaletteTitle(t *testing.T) {
	title := func() string {
		for _, it := range Palette(Resolved{}, "verbosity").Items {
			if it.Action == ActVerbosityCycle {
				return it.Title
			}
		}
		return ""
	}
	t.Cleanup(func() { SetTitle(ActVerbosityCycle, "") })
	SetTitle(ActVerbosityCycle, "Verbosity: Low")
	if got := title(); got != "Verbosity: Low" {
		t.Fatalf("title %q", got)
	}
	SetTitle(ActVerbosityCycle, "")
	if got := title(); got != "Verbosity: Medium" {
		t.Fatalf("registry title %q", got)
	}
}
