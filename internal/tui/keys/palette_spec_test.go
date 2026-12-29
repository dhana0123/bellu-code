package keys

import "testing"

func palTitles(items []PaletteItem, group string) []string {
	var out []string
	for _, it := range items {
		if it.Group == group {
			out = append(out, it.Title)
		}
	}
	return out
}

func TestPaletteSuggestedRowsFollowTheirConditions(t *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	t.Cleanup(func() { SetPaletteState(PaletteState{TabsOn: true}) })
	SetPaletteState(PaletteState{TabsOn: true})
	got := palTitles(Palette(res, "").Items, GroupSuggested)
	want := []string{"Connect to Bellu Intel", "Switch model", "Open settings", "View status"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	SetPaletteState(PaletteState{TabsOn: true, HasSessions: true, InSession: true, NoProvider: true})
	if got := palTitles(Palette(res, "").Items, GroupSuggested); len(got) != 7 || got[0] != "Connect to Bellu Intel" || got[1] != "Switch session" || got[4] != "Connect an integration" {
		t.Fatalf("got %v", got)
	}
	if got := palTitles(Palette(res, "model").Items, GroupSuggested); len(got) != 0 {
		t.Fatalf("Suggested shown while searching: %v", got)
	}
}

func TestPaletteTabsOffShowsQuickSlotsAndHidesTabRows(t *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	t.Cleanup(func() { SetPaletteState(PaletteState{TabsOn: true}) })
	SetPaletteState(PaletteState{TabsOn: false})
	var titles = map[string]bool{}
	for _, it := range Palette(res, "").Items {
		titles[it.Title] = true
	}
	if !titles["Switch to session in quick slot 3"] || titles["Next tab"] || titles["Switch to tab 3"] {
		t.Fatalf("tabs off rows wrong: %v", titles)
	}
}

func TestSlashAliasesOmitUsage(t *testing.T) {
	if _, ok := SlashAliasAction("usage"); ok {
		t.Fatal("/usage must not exist")
	}
	if a, ok := SlashAliasAction("Quit"); !ok || a != ActExit {
		t.Fatalf("got %v %v", a, ok)
	}
}
