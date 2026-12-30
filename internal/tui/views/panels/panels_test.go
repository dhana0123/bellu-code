package panels

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func ck(s string) dialogs.Key {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	k := dialogs.Key{Chord: c}
	if len([]rune(s)) == 1 {
		k.Text = s
	}
	if s == "esc" {
		k.Action = keys.ActDialogCancel
	}
	return k
}

var plain = theme.Profile{NoColor: true}

func screenOf(d dialogs.Dialog, w, h int) string { return strings.Join(d.Render(w, h), "\n") }

// answer feeds the effect the panel asked for with data.
func answer(t *testing.T, p *Panel, data any) {
	t.Helper()
	effs := p.Drain().Effects
	if len(effs) != 1 || effs[0].Kind != EffLoad {
		t.Fatalf("effects = %+v", effs)
	}
	p.Update(Loaded{Panel: p.kind, SessionID: p.session, Req: effs[0].Args["req"], Data: data})
}

func TestChangesListsCountsBinaryAndDiff(t *testing.T) {
	p := NewChanges("s1", plain)
	answer(t, p, []wire.FileChange{
		{Path: "a.go", Status: "modified", Additions: 12, Deletions: 3, Patch: "--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,1 @@\n-old\n+new\n"},
		{Path: "logo.png", Status: "added", Binary: true},
	})
	s := screenOf(p, 60, 12)
	for _, want := range []string{"M  a.go  +12 -3", "A  logo.png  binary", "2 changed files  +12 -3"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
	p.Key(ck("enter"))
	if s := screenOf(p, 60, 12); !p.Detail() || !strings.Contains(s, "new") || !strings.Contains(s, "old") {
		t.Fatalf("diff view not shown:\n%s", s)
	}
	if r := p.Key(ck("esc")); !r.Done {
		t.Fatal("esc must close the panel, even from the diff view")
	}
	p2 := NewChanges("s1", plain)
	answer(t, p2, []wire.FileChange{{Path: "logo.png", Binary: true}})
	p2.Key(ck("enter"))
	if s := screenOf(p2, 60, 8); !strings.Contains(s, BinaryNoDiff) {
		t.Fatalf("binary marker missing:\n%s", s)
	}
	p2.Key(ck("left"))
	if p2.Detail() {
		t.Fatal("left must return to the list")
	}
}

func TestChangesEmptyMessage(t *testing.T) {
	p := NewChanges("s1", plain)
	answer(t, p, []wire.FileChange(nil))
	if s := screenOf(p, 60, 8); !strings.Contains(s, NoChanges) {
		t.Fatalf("empty message missing:\n%s", s)
	}
}

func TestFailureNamesPanelKeepsDataAndRetries(t *testing.T) {
	p := NewChanges("s1", plain)
	answer(t, p, []wire.FileChange{{Path: "a.go", Additions: 1}})
	p.Key(ck("r"))
	eff := p.Drain().Effects
	if len(eff) != 1 {
		t.Fatalf("reload effects %+v", eff)
	}
	p.Update(Failed{Panel: KindChanges, SessionID: "s1", Req: "list", Err: "boom"})
	s := screenOf(p, 70, 8)
	if !strings.Contains(s, "Changes panel: could not load the changed files: boom") || !strings.Contains(s, "r to retry") {
		t.Fatalf("error line:\n%s", s)
	}
	if !strings.Contains(s, "a.go") {
		t.Fatalf("data lost after the failure:\n%s", s)
	}
	p.Key(ck("r"))
	if got := p.Drain().Effects; len(got) != 1 || got[0].Args["req"] != "list" || p.Error() != "" {
		t.Fatalf("retry: effects %+v err %q", got, p.Error())
	}
	// A stale answer for another session is ignored.
	p.Update(Loaded{Panel: KindChanges, SessionID: "other", Req: "list", Data: []wire.FileChange{{Path: "zzz"}}})
	if strings.Contains(strings.Join(p.Rows(), "\n"), "zzz") {
		t.Fatal("answer of another session applied")
	}
}

func TestFilesBrowseAndView(t *testing.T) {
	p := NewFiles("s1", plain)
	p.Drain()
	p.Update(Loaded{Panel: KindFiles, SessionID: "s1", Req: "tree:", Data: api.TreeListing{Entries: []api.TreeEntry{
		{Name: "src", Path: "src", Dir: true}, {Name: "main.go", Path: "main.go"}}}})
	if got := strings.Join(p.Rows(), "|"); got != "▸ src/|  main.go" {
		t.Fatalf("rows %q", got)
	}
	p.Key(ck("enter")) // open src
	if e := p.Drain().Effects; len(e) != 1 || e[0].Args["req"] != "tree:src" {
		t.Fatalf("open folder effects %+v", e)
	}
	p.Update(Loaded{Panel: KindFiles, SessionID: "s1", Req: "tree:src", Data: api.TreeListing{Path: "src",
		Entries: []api.TreeEntry{{Name: "x.go", Path: "src/x.go"}}}})
	if got := strings.Join(p.Rows(), "|"); got != "▸ ..|  x.go" {
		t.Fatalf("rows %q", got)
	}
	p.Key(ck("down"))
	p.Key(ck("enter"))
	if e := p.Drain().Effects; len(e) != 1 || e[0].Args["req"] != "file:src/x.go" {
		t.Fatalf("open file effects %+v", e)
	}
	p.Update(Loaded{Panel: KindFiles, SessionID: "s1", Req: "file:src/x.go", Data: api.FileContent{Content: "package x\n\tvar a = 1\n"}})
	if s := screenOf(p, 50, 8); !p.Detail() || !strings.Contains(s, "package x") || !strings.Contains(s, "    var a = 1") {
		t.Fatalf("file view:\n%s", s)
	}
	p.Key(ck("left")) // back to the list
	if p.Detail() {
		t.Fatal("viewer still open")
	}
	p.Key(ck("left")) // up one folder
	if e := p.Drain().Effects; len(e) != 1 || e[0].Args["req"] != "tree:" {
		t.Fatalf("parent effects %+v", e)
	}
}

func TestContextShowsUsageAndStatistics(t *testing.T) {
	p := NewContext("s1", plain)
	answer(t, p, ContextData{
		Usage: api.ContextUsage{Model: "a/b", Limit: 1000, Used: 250, Measured: true,
			Parts: []api.ContextPart{{Kind: "system", Tokens: 100}, {Kind: "conversation", Tokens: 150}}},
		Stats: &api.SessionStats{Input: 11, Output: 22, CacheRead: 33, Cost: 0.5, UserMessages: 2, AssistantMessages: 3},
	})
	s := screenOf(p, 70, 20)
	for _, want := range []string{"250 of 1000 tokens (25%)", "system", "conversation", "input        11", "output       22", "cache read   33", "$0.5000"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
	p = NewContext("s1", plain)
	answer(t, p, ContextData{StatsErr: "stats down"})
	if s := screenOf(p, 70, 20); !strings.Contains(s, "could not load the statistics: stats down") {
		t.Fatalf("stats error:\n%s", s)
	}
}

func TestTasksListSubagentsAndShellsOfTheSession(t *testing.T) {
	p := NewTasks("s1", plain)
	answer(t, p, TasksData{
		Children: []api.BackgroundChild{{Agent: "explore", SessionID: "c1"}},
		Shells:   []api.ShellInfo{{SessionID: "s1", Command: "sleep 9", Status: "running"}, {SessionID: "other", Command: "ls", Status: "running"}},
	})
	s := screenOf(p, 60, 10)
	if !strings.Contains(s, "explore  session c1") || !strings.Contains(s, "sleep 9") || strings.Contains(s, "ls") {
		t.Fatalf("tasks:\n%s", s)
	}
	p = NewTasks("s1", plain)
	answer(t, p, TasksData{})
	if s := screenOf(p, 60, 10); !strings.Contains(s, NoTasks) {
		t.Fatalf("empty:\n%s", s)
	}
}

func TestQueueKeepsSubmissionOrderAndCap(t *testing.T) {
	var items []api.InboxItem
	for i := 25; i >= 1; i-- { // shuffled order on the wire
		items = append(items, api.InboxItem{ID: "i", Seq: int64(i), Kind: "prompt", Status: "pending", Text: "p" + string(rune('a'+i-1))})
	}
	items = append(items, api.InboxItem{Seq: 99, Kind: "prompt", Status: "delivered", Text: "done"})
	q, hidden := BuildQueue(items)
	if q.Len() != 20 || hidden != 5 {
		t.Fatalf("len %d hidden %d", q.Len(), hidden)
	}
	if q.Items()[0].Text != "pa" || q.Items()[19].Text != "pt" {
		t.Fatalf("order %q ... %q", q.Items()[0].Text, q.Items()[19].Text)
	}
	p := NewQueue("s1", plain)
	answer(t, p, items[len(items)-4:]) // seq 3,2,1 pending plus the delivered item
	if got := strings.Join(p.Rows(), "|"); got != " 1. pa| 2. pb| 3. pc" {
		t.Fatalf("rows %q", got)
	}
	p = NewQueue("s1", plain)
	answer(t, p, []api.InboxItem(nil))
	if s := screenOf(p, 40, 6); !strings.Contains(s, NoQueue) {
		t.Fatalf("empty:\n%s", s)
	}
}

func TestWorktreesSchedulesArtifacts(t *testing.T) {
	w := NewWorktrees("s1", "proj", plain)
	if e := w.Drain().Effects; e[0].Args["project_id"] != "proj" {
		t.Fatalf("project not sent: %+v", e)
	}
	w.Update(Loaded{Panel: KindWorktrees, SessionID: "s1", Req: "list", Data: []api.Worktree{{Branch: "feat", Head: "0123456789", Directory: "/w/feat"}}})
	if s := screenOf(w, 60, 6); !strings.Contains(s, "feat  01234567  /w/feat") {
		t.Fatalf("worktrees:\n%s", s)
	}

	sc := NewSchedules("s1", plain)
	answer(t, sc, []api.Schedule{{ID: "sc1", Name: "nightly", Prompt: "run the tests", When: api.ScheduleWhen{Cron: "0 2 * * *"}, Status: "active", NextDue: 1767268800000}})
	if s := screenOf(sc, 80, 6); !strings.Contains(s, "nightly  cron 0 2 * * *  active  next 2026-01-01 12:00 UTC") {
		t.Fatalf("schedules:\n%s", s)
	}
	sc.Key(ck("enter"))
	if s := screenOf(sc, 80, 10); !strings.Contains(s, "run the tests") {
		t.Fatalf("schedule detail:\n%s", s)
	}

	ar := NewArtifacts("s1", plain)
	answer(t, ar, []api.Artifact{{ID: "a1", Title: "Report", Entry: "index.md", Version: 2, Files: []api.ArtifactFile{{Path: "index.md"}}}})
	if s := screenOf(ar, 70, 6); !strings.Contains(s, "Report  v2  index.md  (1 files)") {
		t.Fatalf("artifacts:\n%s", s)
	}
	ar.Key(ck("enter"))
	if e := ar.Drain().Effects; len(e) != 1 || e[0].Args["req"] != "preview:a1" {
		t.Fatalf("preview effects %+v", e)
	}
	ar.Update(Loaded{Panel: KindArtifacts, SessionID: "s1", Req: "preview:a1", Data: api.ArtifactPreview{Content: "# Hello\n"}})
	if s := screenOf(ar, 70, 6); !strings.Contains(s, "# Hello") || !strings.Contains(s, "Report") {
		t.Fatalf("preview:\n%s", s)
	}
}

func TestEveryPanelClosesOnCancel(t *testing.T) {
	for _, d := range []dialogs.Dialog{NewChanges("s", plain), NewFiles("s", plain), NewContext("s", plain), NewTasks("s", plain),
		NewQueue("s", plain), NewWorktrees("s", "", plain), NewSchedules("s", plain), NewArtifacts("s", plain)} {
		if r := d.Key(ck("esc")); !r.Done {
			t.Errorf("%T did not close on the cancel key", d)
		}
	}
	if len(AllKinds()) != 9 {
		t.Errorf("kinds: %v", AllKinds())
	}
	_ = store.DialogKind("")
}
