package dialogs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Tests of task 23.10 (Requirements 22.63 to 22.67): the working-directory
// menu, the changes Dialog and the Draft_Move.

func wsState(dir string) store.State {
	st := store.NewState()
	st.Projects = []store.Project{{ID: "p1", Name: "proj", Path: "/home/u/proj"}}
	st.Sessions = map[string]*store.SessionState{
		"s1": {Meta: wire.SessionInfo{ID: "s1", ProjectID: "p1", Directory: dir}},
	}
	return st
}

func trees() WorktreesLoaded {
	return WorktreesLoaded{Items: []WorktreeRow{
		{Directory: "/w/feat", Branch: "feat", Head: "abc1234"},
		{Directory: "/w/fix", Branch: "fix", Head: "def5678"},
	}}
}

func titles(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func TestWorkDirMenuListsCopyRevealAndMoveOnlyWithWorktrees(t *testing.T) {
	env := pathEnv(false, true, true)
	d := NewWorkDirMenu(wsState(""), "s1", env)
	if got := strings.Join(titles(d.Items()), ","); got != "Copy path,Reveal folder" {
		t.Fatalf("before the worktrees load: %s", got)
	}
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffWorktreesLoad || em.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("worktree load effect: %+v", em)
	}
	d.Update(WorktreesLoaded{})
	if got := strings.Join(titles(d.Items()), ","); got != "Copy path,Reveal folder" {
		t.Fatalf("no worktree must hide Move session: %s", got)
	}
	d.Update(trees())
	if got := strings.Join(titles(d.Items()), ","); got != "Copy path,Reveal folder,Move session" {
		t.Fatalf("with worktrees: %s", got)
	}
	if d.Path() != "/home/u/proj" {
		t.Fatalf("path %q", d.Path())
	}
	// Reveal folder follows the Path_Menu rule (22.62): not over ssh.
	d = NewWorkDirMenu(wsState("/w/feat"), "s1", pathEnv(true, true, true))
	d.Update(trees())
	if got := strings.Join(titles(d.Items()), ","); got != "Copy path,Move session" || d.Path() != "/w/feat" {
		t.Fatalf("ssh: %s path %q", got, d.Path())
	}
}

func TestWorkDirMenuCopyAndRevealEmitThePathEffects(t *testing.T) {
	d := NewWorkDirMenu(wsState("/w/feat"), "s1", pathEnv(false, true, true))
	d.Drain()
	if r := d.Key(k("enter")); !r.Done || !r.Accepted {
		t.Fatalf("%+v", r)
	}
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyPath || em.Effects[0].Args["path"] != "/w/feat" {
		t.Fatalf("%+v", em)
	}
	d = NewWorkDirMenu(wsState("/w/feat"), "s1", pathEnv(false, true, true))
	d.Drain()
	d.Key(k("down"))
	d.Key(k("enter"))
	if em := d.Drain(); len(em.Effects) != 1 || em.Effects[0].Kind != EffOpenPath {
		t.Fatalf("%+v", em)
	}
}

func TestWorkDirMenuMoveSessionListsWorktreesAndTheProjectFolder(t *testing.T) {
	d := NewWorkDirMenu(wsState("/w/feat"), "s1", pathEnv(false, false, false))
	d.Update(trees())
	d.Key(k("down")) // Move session (no Reveal folder: the folder does not exist)
	if r := d.Key(k("enter")); r.Done {
		t.Fatalf("Move session opens the list and keeps the menu: %+v", r)
	}
	rows := d.MoveItems()
	if len(rows) != 3 || rows[0].Title != "Project folder" || !strings.Contains(rows[1].Title, "/w/feat") {
		t.Fatalf("rows %+v", rows)
	}
	if rows[1].Hint != "current" || rows[0].Hint != "" || rows[2].Hint != "" {
		t.Fatalf("current marks %+v", rows)
	}
	// esc goes back to the menu, a second esc closes.
	if r := d.Key(k("esc")); r.Done || d.MoveItems() != nil {
		t.Fatalf("esc in the list: %+v", r)
	}
	if r := d.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("esc in the menu: %+v", r)
	}
}

func TestWorkDirMenuPicksADirectoryAndTheProjectFolder(t *testing.T) {
	pick := func(down int) (Result, *WorkDirMenu) {
		d := NewWorkDirMenu(wsState("/w/feat"), "s1", pathEnv(false, false, false))
		d.Update(trees())
		d.Key(k("down"))
		d.Key(k("enter"))
		for i := 0; i < down; i++ {
			d.Key(k("down"))
		}
		return d.Key(k("enter")), d
	}
	r, _ := pick(2) // /w/fix
	if p, ok := r.Value.(WsMovePick); !ok || !r.Accepted || p.Directory != "/w/fix" || p.SessionID != "s1" {
		t.Fatalf("worktree: %+v", r)
	}
	r, _ = pick(0) // the project folder: an empty directory for the Core
	if p, ok := r.Value.(WsMovePick); !ok || !r.Accepted || p.Directory != "" || p.SessionID != "s1" {
		t.Fatalf("project folder: %+v", r)
	}
	// Picking the folder the session already works in moves nothing.
	r, d := pick(1)
	if !r.Done || r.Accepted {
		t.Fatalf("current folder: %+v", r)
	}
	if em := d.Drain(); len(em.Msgs) != 1 {
		t.Fatalf("an info toast says so: %+v", em)
	}
}

func TestWorkDirMenuDoneStartsTheChangesCheck(t *testing.T) {
	f, ok := Lookup(KindWorkDirMenu)
	if !ok {
		t.Fatal("not registered")
	}
	st := wsState("")
	e := f(Env{State: st}, store.DialogState{Kind: KindWorkDirMenu, Args: map[string]string{"session_id": "s1"}})
	if e == nil || e.Done == nil {
		t.Fatal("entry")
	}
	fu := e.Done(Env{}, Result{Done: true, Accepted: true, Value: WsMovePick{SessionID: "s1", Directory: "/w/fix"}})
	if len(fu.Effects) != 1 || fu.Effects[0].Kind != EffWsCheck || fu.Effects[0].Args["directory"] != "/w/fix" ||
		fu.Effects[0].Args["op"] != WsOpSession {
		t.Fatalf("%+v", fu)
	}
	if fu := e.Done(Env{}, Result{Done: true, Accepted: true, Value: PathCopy}); len(fu.Effects) != 0 {
		t.Fatalf("copy needs no check: %+v", fu)
	}
	if f(Env{State: store.NewState()}, store.DialogState{Kind: KindWorkDirMenu}) != nil {
		t.Fatal("no session, no dialog")
	}
}

func TestWsChangesDialogListsFilesAndSaysOnlyTheSessionMoves(t *testing.T) {
	files := []WsFile{{Path: "a.go", Status: "modified", Additions: 3, Deletions: 1}, {Path: "b.go", Status: "added", Additions: 9},
		{Path: "c.go", Status: "deleted", Deletions: 4}}
	d := NewWsChanges(store.NewState(), WsChangesDecision{Op: WsOpSession, SessionID: "s1", Directory: "/w/fix"}, files)
	text := render.Plain(strings.Join(d.Render(80, 20), "\n"))
	for _, want := range []string{"File changes found", "M  a.go  +3 -1", "A  b.go  +9 -0", "D  c.go  +0 -4",
		"Core keeps these changes in the old directory", "Only the session moves", "Move session", "Cancel"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	// The Core message of the Dialog never says the changes move.
	if strings.Contains(strings.ToLower(text), "changes move") {
		t.Errorf("the Dialog must not claim the changes move:\n%s", text)
	}
}

func TestWsChangesDialogConfirmsOrCancels(t *testing.T) {
	dec := WsChangesDecision{Op: WsOpDraft, SessionID: "s1", Branch: "feat"}
	mk := func() *WsChangesDialog { return NewWsChanges(store.NewState(), dec, []WsFile{{Path: "a"}}) }
	if r := mk().Key(k("enter")); !r.Done || !r.Accepted || r.Value != dec {
		t.Fatalf("enter on Move session: %+v", r)
	}
	d := mk()
	d.Key(k("right"))
	if d.Choice() != "cancel" {
		t.Fatal("right selects Cancel")
	}
	if r := d.Key(k("enter")); !r.Done || r.Accepted {
		t.Fatalf("enter on Cancel: %+v", r)
	}
	if r := mk().Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("esc: %+v", r)
	}
	if r := mk().Key(Key{Text: "y", Chord: k("y").Chord}); !r.Accepted {
		t.Fatalf("y: %+v", r)
	}
}

func TestWsChangesStateRoundTripsThroughTheFactory(t *testing.T) {
	c := WsChecked{Op: WsOpDraft, SessionID: "s1", Branch: "feat", Files: []WsFile{{Path: "x.go", Status: "added", Additions: 2}}}
	ds := WsChangesState(c)
	f, ok := Lookup(KindWsChanges)
	if !ok {
		t.Fatal("not registered")
	}
	e := f(Env{State: store.NewState()}, ds)
	got := e.Dialog.(*WsChangesDialog)
	if len(got.Files()) != 1 || got.Files()[0].Path != "x.go" {
		t.Fatalf("%+v", got.Files())
	}
	fu := e.Done(Env{}, Result{Done: true, Accepted: true, Value: got.dec})
	if len(fu.Effects) != 1 || fu.Effects[0].Kind != EffWsDraftCreate || fu.Effects[0].Args["branch"] != "feat" {
		t.Fatalf("%+v", fu)
	}
	if p, ok := fu.Msgs[0].(WsDraftProgress); !ok || p.Stage != "Creating worktree…" || p.SessionID != "s1" {
		t.Fatalf("progress %+v", fu.Msgs)
	}
	// A cancelled Dialog does nothing.
	if fu := e.Done(Env{}, Result{Done: true}); len(fu.Effects)+len(fu.Msgs) != 0 {
		t.Fatalf("%+v", fu)
	}
	raw, _ := json.Marshal(c.Files)
	if ds.Args["files"] != string(raw) {
		t.Fatalf("args %v", ds.Args)
	}
}

func TestWsRunPicksTheEffectOfTheOperation(t *testing.T) {
	s := WsRun(WsChangesDecision{Op: WsOpSession, SessionID: "s1", Directory: ""})
	if len(s.Effects) != 1 || s.Effects[0].Kind != EffWsMove || s.Effects[0].Args["directory"] != "" || len(s.Msgs) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestMoveDraftAsksForTheNameThenChecksTheChanges(t *testing.T) {
	f, ok := Lookup(KindMoveDraft)
	if !ok {
		t.Fatal("not registered")
	}
	st := wsState("")
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	e := f(Env{State: st}, store.DialogState{Kind: KindMoveDraft})
	if e == nil {
		t.Fatal("entry")
	}
	if _, ok := e.Dialog.(*WorktreeNameDialog); !ok {
		t.Fatalf("the name Dialog of 21.77 is reused: %T", e.Dialog)
	}
	for _, r := range "my-feature" {
		e.Dialog.Key(Key{Text: string(r)})
	}
	r := e.Dialog.Key(k("enter"))
	fu := e.Done(Env{}, r)
	if len(fu.Effects) != 1 || fu.Effects[0].Kind != EffWsCheck || fu.Effects[0].Args["op"] != WsOpDraft ||
		fu.Effects[0].Args["branch"] != "my-feature" || fu.Effects[0].Args["session_id"] != "s1" {
		t.Fatalf("%+v", fu)
	}
	if fu := e.Done(Env{}, Result{Done: true}); len(fu.Effects) != 0 {
		t.Fatalf("cancel: %+v", fu)
	}
	if f(Env{State: store.NewState()}, store.DialogState{Kind: KindMoveDraft}) != nil {
		t.Fatal("no session, no dialog")
	}
}

func TestWorkspace22DialogsKeepRowsInsideTheirWidth(t *testing.T) {
	long := strings.Repeat("a-long-folder-name/", 8)
	menu := NewWorkDirMenu(wsState("/w/"+long), "s1", pathEnv(false, true, true))
	menu.Update(trees())
	moving := NewWorkDirMenu(wsState("/w/"+long), "s1", pathEnv(false, true, true))
	moving.Update(WorktreesLoaded{Items: []WorktreeRow{{Directory: "/w/" + long, Branch: long}}})
	moving.Key(k("down"))
	moving.Key(k("down"))
	moving.Key(k("enter"))
	var files []WsFile
	for i := 0; i < 30; i++ {
		files = append(files, WsFile{Path: long + "file.go", Status: "modified", Additions: i, Deletions: 1})
	}
	changes := NewWsChanges(store.NewState(), WsChangesDecision{}, files)
	for name, d := range map[string]renderer{"menu": menu, "move": moving, "changes": changes} {
		for _, sz := range [][2]int{{24, 8}, {40, 12}, {70, 20}, {116, 36}} {
			rows := d.Render(sz[0], sz[1])
			if len(rows) == 0 || len(rows) > sz[1] {
				t.Errorf("%s at %v drew %d rows", name, sz, len(rows))
			}
			for i, r := range rows {
				if w := render.Width(r); w > sz[0] {
					t.Errorf("%s at %v: row %d is %d cells", name, sz, i, w)
				}
			}
		}
	}
}
