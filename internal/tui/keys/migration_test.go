package keys

import "testing"

// Every previous default chord is still bound to its action, or the migration
// rows list it: no chord is dropped silently (Requirement 3.5).
func TestMigrationNoSilentDrops(t *testing.T) {
	cur := defaultChords()
	rows := map[Action]MigrationRow{}
	for _, r := range Migration() {
		rows[r.Action] = r
		if r.NewText() == "" || r.OldText() == "" {
			t.Fatalf("%s: empty text", r.Action)
		}
	}
	known := map[Action]bool{}
	for _, in := range Registry() {
		known[in.Action] = true
	}
	for _, od := range oldDefaults {
		for _, c := range od.Chords {
			c = canonChord(c)
			if containsStr(cur[od.Action], c) {
				continue
			}
			r, ok := rows[od.Action]
			if !ok || !containsStr(r.Old, c) {
				t.Errorf("%s: old chord %s is neither bound nor listed in the migration", od.Action, c)
			}
		}
	}
	for _, r := range rows {
		if len(r.New) == 0 && !known[r.Action] {
			t.Errorf("%s: no longer an action; row says palette only", r.Action)
		}
	}
}

func TestMigrationHasKnownMoves(t *testing.T) {
	by := map[Action]MigrationRow{}
	for _, r := range Migration() {
		by[r.Action] = r
	}
	if r, ok := by[ActThemeList]; !ok || len(r.New) != 0 || r.NewText() != "palette only" {
		t.Fatalf("theme list should be palette only: %+v", r)
	}
	if len(by) == 0 {
		t.Fatal("no migration rows")
	}
}
