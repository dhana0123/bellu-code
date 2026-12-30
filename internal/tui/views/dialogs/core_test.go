package dialogs

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func typeInto(d Dialog, s string) {
	for _, r := range s {
		d.Key(typed(string(r)))
	}
}

func resolved(t *testing.T) keys.Resolved {
	t.Helper()
	res, _ := keys.Resolve(keys.Defaults(), nil)
	return res
}

func TestPaletteListsEveryActionWithItsKey(t *testing.T) {
	res := resolved(t)
	p := NewPalette(res)
	rows := p.Rows()
	want := keys.Palette(res, "").Items
	if len(rows) != len(want) {
		t.Fatalf("palette has %d rows, keys.Palette lists %d", len(rows), len(want))
	}
	for _, it := range want {
		row := it.Title + "\t" + it.Hint()
		found := false
		for _, r := range rows {
			found = found || r == row
		}
		if !found {
			t.Errorf("missing row %q", row)
		}
	}
	out := strings.Join(p.Render(60, 20), "\n")
	if !strings.Contains(out, "Suggested") || !strings.Contains(out, "Commands") || !strings.Contains(out, "Search commands") {
		t.Fatalf("title, placeholder or Suggested group missing:\n%s", out)
	}
	if strings.Contains(out, "enter run") || strings.Contains(out, "Command palette") {
		t.Fatalf("old title or footer still shown:\n%s", out)
	}
}
func TestPaletteFilterAndChoose(t *testing.T) {
	p := NewPalette(resolved(t))
	typeInto(p, "new ses")
	r := p.Key(k("enter"))
	if !r.Done || !r.Accepted || r.Value != keys.ActSessionNew {
		t.Fatalf("got %+v", r)
	}
	p = NewPalette(resolved(t))
	typeInto(p, "zzzzqq")
	if len(p.Rows()) != 0 {
		t.Fatal("nonsense query matched")
	}
	out := strings.Join(p.Render(60, 10), "\n")
	if !strings.Contains(out, "No matching command") || !strings.Contains(out, "zzzzqq") {
		t.Fatalf("empty state must keep the search text:\n%s", out)
	}
	if r := p.Key(k("enter")); r.Done {
		t.Fatal("enter on an empty list must not close")
	}
}
func TestPaletteSearchShowsTheGroupColumnAndHidesSuggested(t *testing.T) {
	p := NewPalette(resolved(t))
	typeInto(p, "switch model")
	for _, row := range p.Rows() {
		if strings.Contains(row, ":") && !strings.Contains(row, "Settings") {
			t.Fatalf("title has a category prefix: %q", row)
		}
	}
	out := strings.Join(p.Render(80, 12), "\n")
	if strings.Contains(out, "Suggested") || !strings.Contains(out, "Agent") {
		t.Fatalf("search must hide Suggested and show the group column:\n%s", out)
	}
}
func TestHelpNamesThePaletteChordAndShowsTheMigrationNote(t *testing.T) {
	res, _ := keys.Resolve(keys.Defaults(), map[keys.Action][]string{keys.ActPalette: {"ctrl+g"}})
	out := strings.Join(NewHelp(res).Render(80, 20), "\n")
	for _, want := range []string{"Help", "esc/enter", "Press ctrl+g to see all available actions and commands", "Migration note"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help lacks %q:\n%s", want, out)
		}
	}
	note := strings.Join(NewMigrationNote(res).Render(80, 20), "\n")
	if strings.Contains(note, "Press ctrl+g") || !strings.Contains(note, "Migration note") {
		t.Fatalf("note dialog:\n%s", note)
	}
}

func TestHelpScrollsAndCloses(t *testing.T) {
	res, _ := keys.Resolve(keys.Defaults(), nil)
	h := NewHelp(res)
	first := h.Render(60, 8)[2]
	h.Key(k("pgdn"))
	if h.Render(60, 8)[2] == first {
		t.Fatal("pgdn did not scroll")
	}
	if r := h.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("esc: %+v", r)
	}
	if r := h.Key(k("enter")); !r.Done || !r.Accepted {
		t.Fatalf("enter: %+v", r)
	}
}

func catalog() store.State {
	st := store.NewState()
	st.Models = store.ModelCatalog{
		Providers: []wire.ProviderEntry{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}},
		Models: []wire.ModelEntry{
			{ProviderID: "a", ModelID: "a1", Name: "Alpha One", Efforts: []string{"low", "high"}},
			{ProviderID: "a", ModelID: "a2", Name: "Alpha Two"},
			{ProviderID: "b", ModelID: "b1", Name: "Beta One", Efforts: []string{"low", "medium", "high"}},
			{ProviderID: "b", ModelID: "b2", Name: "Beta Two"},
			{ProviderID: "b", ModelID: "b3", Name: "Beta Three"},
			{ProviderID: "b", ModelID: "b4", Name: "Beta Four"},
			{ProviderID: "b", ModelID: "b5", Name: "Beta Five"},
			{ProviderID: "b", ModelID: "b6", Name: "Beta Six"},
			{ProviderID: "b", ModelID: "b7", Name: "Beta Seven"},
		},
	}
	st.Favorites = map[wire.ModelRef]bool{{ProviderID: "a", ModelID: "a2"}: true}
	for _, id := range []string{"b1", "a2", "b2", "b3", "b4", "b5", "b6"} {
		p := "b"
		if id == "a2" {
			p = "a"
		}
		st.Recent = append(st.Recent, wire.ModelRef{ProviderID: p, ModelID: id})
	}
	st.Selection = store.ModelSelection{Model: wire.ModelRef{ProviderID: "b", ModelID: "b1"}, Effort: "medium"}
	return st
}

func TestModelGroupsFavoritesRecentThenProviders(t *testing.T) {
	d := NewModelDialog(catalog())
	var groups []string
	for _, row := range d.Visible() {
		g := strings.SplitN(row, "\t", 2)[0]
		if len(groups) == 0 || groups[len(groups)-1] != g {
			groups = append(groups, g)
		}
	}
	if strings.Join(groups, ",") != "Favorites,Recent,Beta,Alpha" && strings.Join(groups, ",") != "Favorites,Recent,Alpha,Beta" {
		t.Fatalf("group order %v", groups)
	}
	if groups[0] != GroupFavorites || groups[1] != GroupRecent {
		t.Fatalf("group order %v", groups)
	}
	recent := 0
	for _, row := range d.Visible() {
		if strings.HasPrefix(row, GroupRecent+"\t") {
			recent++
			if strings.HasSuffix(row, "a/a2") {
				t.Fatal("a favorite appears in Recent")
			}
		}
	}
	if recent != store.MaxRecentModels {
		t.Fatalf("recent has %d entries, want %d", recent, store.MaxRecentModels)
	}
}

func TestModelFilterIgnoresCaseAndKeepsText(t *testing.T) {
	d := NewModelDialog(catalog())
	typeInto(d, "BETA t")
	for _, row := range d.Visible() {
		id := strings.SplitN(row, "\t", 2)[1]
		if !strings.HasPrefix(id, "b/") {
			t.Fatalf("unexpected %s", row)
		}
	}
	if len(d.Visible()) != 2 { // Beta Two, Beta Three
		t.Fatalf("visible %v", d.Visible())
	}
	d = NewModelDialog(catalog())
	typeInto(d, "nothing like this")
	if len(d.Visible()) != 0 || d.Filter() != "nothing like this" {
		t.Fatal("empty result must keep the filter")
	}
	if out := strings.Join(d.Render(60, 12), "\n"); !strings.Contains(out, "No models match") {
		t.Fatalf("no empty message:\n%s", out)
	}
	// A provider-name match lists the provider's models.
	d = NewModelDialog(catalog())
	typeInto(d, "alpha")
	if len(d.Visible()) != 2 {
		t.Fatalf("provider search: %v", d.Visible())
	}
}

func TestModelChooseKeepsOrAdjustsEffort(t *testing.T) {
	d := NewModelDialog(catalog())
	typeInto(d, "Alpha One")
	r := d.Key(k("enter"))
	c, ok := r.Value.(ModelChoice)
	if !r.Done || !ok || c.Ref.ModelID != "a1" {
		t.Fatalf("got %+v", r)
	}
	if c.Effort != "low" || c.Notice == "" { // "medium" is unsupported; nearest is low (lower on a tie)
		t.Fatalf("effort %q notice %q", c.Effort, c.Notice)
	}
}

func TestModelEffortControl(t *testing.T) {
	d := NewModelDialog(catalog())
	typeInto(d, "Beta One")
	d.Key(k("ctrl+e"))
	out := strings.Join(d.Render(60, 12), "\n")
	for _, want := range []string{"low", "medium", "high", "● medium"} {
		if !strings.Contains(out, want) {
			t.Fatalf("effort list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "xhigh") {
		t.Fatal("unsupported level listed")
	}
	d.Key(k("down"))
	r := d.Key(k("enter"))
	if c, _ := r.Value.(ModelChoice); !r.Done || c.Effort != "high" {
		t.Fatalf("got %+v", r)
	}
	// A model without efforts shows the notice and lists no level.
	d = NewModelDialog(catalog())
	typeInto(d, "Beta Two")
	d.Key(k("ctrl+e"))
	if out := strings.Join(d.Render(60, 12), "\n"); !strings.Contains(out, "no effort setting") {
		t.Fatalf("notice missing:\n%s", out)
	}
	// esc leaves the effort control but not the dialog.
	if r := d.Key(k("esc")); r.Done {
		t.Fatal("esc in the effort control closed the dialog")
	}
}

func TestModelFavoriteIsConfirmedByCore(t *testing.T) {
	d := NewModelDialog(catalog())
	d.Drain()
	typeInto(d, "Beta One")
	d.Key(k("ctrl+f"))
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffToggleFavorite || em.Effects[0].Args["on"] != "true" {
		t.Fatalf("effects %+v", em.Effects)
	}
	if len(d.Favorites()) != 1 {
		t.Fatal("favorite shown before the Core confirmed")
	}
	ref := wire.ModelRef{ProviderID: "b", ModelID: "b1"}
	d.Update(FavoriteResult{Ref: ref, On: true, Err: "disk full"})
	if len(d.Favorites()) != 1 {
		t.Fatal("rejected toggle changed the favorites")
	}
	if em := d.Drain(); len(em.Msgs) != 1 {
		t.Fatalf("an error message is expected: %+v", em)
	}
	d.Key(k("ctrl+f"))
	d.Update(FavoriteResult{Ref: ref, On: true, Favorites: []wire.ModelRef{{ProviderID: "a", ModelID: "a2"}, ref}})
	if len(d.Favorites()) != 2 {
		t.Fatal("confirmed favorite missing")
	}
}

func TestModelLoadFailureShowsErrorAndRetries(t *testing.T) {
	d := NewModelDialog(store.NewState())
	d.Drain()
	d.Update(ModelsFailed{Err: "connection refused"})
	if out := strings.Join(d.Render(70, 10), "\n"); !strings.Contains(out, "connection refused") || !strings.Contains(out, "retry") {
		t.Fatalf("error not shown:\n%s", out)
	}
	if r := d.Key(k("enter")); r.Done {
		t.Fatal("enter must retry, not close")
	}
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffLoadModels {
		t.Fatalf("retry effect missing: %+v", em)
	}
	d.Update(ModelsLoaded{Providers: catalog().Models.Providers, Models: catalog().Models.Models})
	if d.Error() != "" || len(d.Visible()) == 0 {
		t.Fatal("reload did not clear the error")
	}
}

func TestAgentDialogMarksActiveAndSkipsSubagents(t *testing.T) {
	st := store.NewState()
	st.ActiveAgent = "plan"
	st.Agents = []wire.AgentEntry{{Name: "build", Mode: "primary"}, {Name: "plan", Mode: "primary", Label: "Plan"},
		{Name: "helper", Mode: "subagent"}, {Name: "secret", Mode: "primary", Hidden: true}}
	d := NewAgentDialog(st)
	if got := strings.Join(d.Names(), ","); got != "build,plan" {
		t.Fatalf("agents %s", got)
	}
	if out := strings.Join(d.Render(50, 8), "\n"); !strings.Contains(out, "● Plan") {
		t.Fatalf("active agent not marked:\n%s", out)
	}
	d.Key(k("down"))
	if r := d.Key(k("enter")); r.Value != (AgentChoice{Name: "plan"}) {
		t.Fatalf("got %+v", r)
	}
}

func sessionState() store.State {
	st := store.NewState()
	st.Projects = []store.Project{{ID: "p1", Name: "web"}, {ID: "p2", Name: "api"}}
	add := func(id, title, proj string, updated int64, busy bool) {
		st.SessionList = append(st.SessionList, store.SessionSummary{ID: id, Title: title, TimeUpdated: updated, Busy: busy})
		st.Sessions[id] = &store.SessionState{Meta: wire.SessionInfo{ID: id, ProjectID: proj}}
	}
	add("s1", "Fix login", "p1", 1000, false)
	add("s2", "Add cache", "p2", 5000, true)
	add("s3", "Refactor", "p1", 3000, false)
	return st
}

func TestSessionListGroupsSearchesAndShowsBusy(t *testing.T) {
	now := time.UnixMilli(5000).Add(3 * time.Hour)
	d := NewSessionList(sessionState(), now)
	if got := strings.Join(d.IDs(), ","); got != "s2,s3,s1" { // api first (newest), then web newest first
		t.Fatalf("order %s", got)
	}
	out := strings.Join(d.Render(60, 14), "\n")
	for _, want := range []string{"api", "web", "Add cache", "busy 3h"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	typeInto(d, "WEB")
	if got := strings.Join(d.IDs(), ","); got != "s3,s1" {
		t.Fatalf("project search: %s", got)
	}
	d.SetFilterForTest("zzz")
	if out := strings.Join(d.Render(60, 8), "\n"); !strings.Contains(out, "No sessions match") {
		t.Fatalf("empty indicator missing:\n%s", out)
	}
}

// SetFilterForTest replaces the search text.
func (d *SessionList) SetFilterForTest(s string) { d.list.setFilter(s) }

func TestSessionListRenameDeleteOpenDialogs(t *testing.T) {
	d := NewSessionList(sessionState(), time.UnixMilli(9000))
	d.Drain()
	d.Key(k("ctrl+r"))
	d.Key(k("down"))
	d.Key(k("ctrl+d"))
	em := d.Drain()
	if len(em.Msgs) != 2 {
		t.Fatalf("msgs %+v", em.Msgs)
	}
	ren := em.Msgs[0].(store.DialogOpened).Dialog
	del := em.Msgs[1].(store.DialogOpened).Dialog
	if ren.Kind != KindRename || ren.Args["session_id"] != "s2" || del.Kind != KindConfirm || del.Args["session_id"] != "s3" {
		t.Fatalf("%+v %+v", ren, del)
	}
	d.Update(SessionOp{Op: "delete", SessionID: "s3"})
	d.Update(SessionOp{Op: "rename", SessionID: "s1", Title: "Fix sign-in"})
	if got := strings.Join(d.IDs(), ","); got != "s2,s1" {
		t.Fatalf("after delete: %s", got)
	}
	if out := strings.Join(d.Render(60, 10), "\n"); !strings.Contains(out, "Fix sign-in") {
		t.Fatalf("rename not shown:\n%s", out)
	}
	d.Key(k("home"))
	if r := d.Key(k("enter")); r.Value != (SessionPick{ID: "s2"}) {
		t.Fatalf("got %+v", r)
	}
}

func TestDeleteConfirmNamesTitleAndDefaultsToNo(t *testing.T) {
	c := NewDeleteConfirm("Fix login")
	if out := strings.Join(c.Render(60, 8), "\n"); !strings.Contains(out, "\"Fix login\"") {
		t.Fatalf("title not named:\n%s", out)
	}
	if r := c.Key(k("enter")); r.Accepted {
		t.Fatal("enter must not confirm a delete")
	}
}

func TestRenameValidatesAndStaysOpenOnFailure(t *testing.T) {
	r := NewRename("s1", "Old")
	for i := 0; i < 3; i++ {
		r.Key(k("backspace"))
	}
	if res := r.Key(k("enter")); res.Done || r.Error() == "" {
		t.Fatal("empty title must be rejected with a message")
	}
	typeInto(r, "  New title  ")
	r.Key(k("enter"))
	em := r.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffSessionRename || em.Effects[0].Args["title"] != "New title" {
		t.Fatalf("effects %+v", em.Effects)
	}
	if res := r.Update(SessionOp{Op: "rename", SessionID: "s1", Err: "rejected"}); res.Done {
		t.Fatal("a failed rename closed the dialog")
	}
	if r.Value() != "  New title  " || !strings.Contains(r.Error(), "rejected") {
		t.Fatalf("input lost or no reason: %q %q", r.Value(), r.Error())
	}
	r.Key(k("enter"))
	if res := r.Update(SessionOp{Op: "rename", SessionID: "s1", Title: "New title"}); !res.Done || !res.Accepted {
		t.Fatal("success must close")
	}
	long := NewRename("s1", strings.Repeat("x", 201))
	if res := long.Key(k("enter")); res.Done || long.Error() == "" || long.Busy() {
		t.Fatal("201 characters must be rejected")
	}
}

func TestThemeDialogPreviewsAndRestores(t *testing.T) {
	st := store.NewState()
	st.Theme = store.ThemeState{Name: "bellu", Mode: "dark"}
	st.Prefs.ThemeMode = "dark"
	d := NewThemeDialog(st, []string{"nord"})
	d.Drain()
	d.Key(k("up")) // Light
	em := d.Drain()
	if len(em.Msgs) != 1 || em.Msgs[0].(ThemePreview).Mode != "light" {
		t.Fatalf("preview %+v", em.Msgs)
	}
	if r := d.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatal("esc must cancel")
	}
	em = d.Drain()
	if p := em.Msgs[len(em.Msgs)-1].(ThemePreview); p.Mode != "dark" || p.Name != "bellu" {
		t.Fatalf("restore %+v", p)
	}
	out := strings.Join(NewThemeDialog(st, []string{"nord"}).Render(50, 14), "\n")
	for _, want := range []string{"Light", "Dark", "System", "Bellu", "nord", "● Dark"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	d = NewThemeDialog(st, []string{"nord"})
	d.Key(k("end"))
	if r := d.Key(k("enter")); r.Value != (ThemePick{Name: "nord"}) {
		t.Fatalf("got %+v", r)
	}
}

func TestStatusDialogKeepsLoadedSectionsWhenOneFails(t *testing.T) {
	d := NewStatusDialog()
	if out := strings.Join(d.Render(60, 10), "\n"); !strings.Contains(out, "Loading") {
		t.Fatal("no loading line")
	}
	d.Update(StatusLoaded{Sections: []StatusSection{
		{Name: SectionCore, Lines: []string{"Version 1.2.3"}},
		{Name: SectionMCP, Err: "no answer within 10 s"},
		{Name: SectionPlugins},
	}})
	out := strings.Join(d.Render(60, 12), "\n")
	for _, want := range []string{"Version 1.2.3", "! no answer within 10 s", "none"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestMessageActionsNameTheMessage(t *testing.T) {
	d := NewMessageActions("s1", "m7")
	d.Key(k("down"))
	d.Key(k("down"))
	r := d.Key(k("enter"))
	if r.Value != (MessageAction{Action: MsgFork, SessionID: "s1", MessageID: "m7"}) {
		t.Fatalf("got %+v", r)
	}
	out := strings.Join(NewMessageActions("s", "m").Render(50, 10), "\n")
	for _, want := range []string{"Copy", "Revert", "Fork", "raw"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestEveryCoreDialogRendersWithinBounds(t *testing.T) {
	res := resolved(t)
	all := map[string]Dialog{
		"palette": NewPalette(res), "help": NewHelp(res), "models": NewModelDialog(catalog()),
		"agents": NewAgentDialog(store.NewState()), "sessions": NewSessionList(sessionState(), time.Now()),
		"themes": NewThemeDialog(store.NewState(), nil), "status": NewStatusDialog(),
		"actions": NewMessageActions("s", "m"), "rename": NewRename("s", "t"), "raw": NewViewer("Raw", "a\nb"),
	}
	for name, d := range all {
		for _, size := range [][2]int{{68, 18}, {30, 6}} {
			lines := d.Render(size[0], size[1])
			if len(lines) > size[1] {
				t.Errorf("%s: %d lines in %d", name, len(lines), size[1])
			}
		}
	}
}
