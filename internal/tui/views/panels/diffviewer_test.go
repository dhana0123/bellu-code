package panels

import (
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var dvANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func dvText(rows []string) string { return dvANSI.ReplaceAllString(strings.Join(rows, "\n"), "") }

func dvPatch(hunks int) string {
	var b strings.Builder
	b.WriteString("--- a/x\n+++ b/x\n")
	for h := 0; h < hunks; h++ {
		b.WriteString("@@ -" + string(rune('1'+h)) + "0,4 +" + string(rune('1'+h)) + "0,4 @@\n ctx\n-old\n+new\n ctx2\n")
	}
	return b.String()
}

func dvFiles() []wire.FileChange {
	return []wire.FileChange{
		{Path: "internal/a/b.go", Status: "modified", Additions: 3, Deletions: 1, Patch: dvPatch(3)},
		{Path: "README.md", Status: "modified", Additions: 1, Deletions: 0, Patch: dvPatch(1)},
		{Path: "internal/a/c.go", Status: "added", Additions: 9, Deletions: 0, Patch: dvPatch(2)},
		{Path: "img.png", Status: "modified", Binary: true},
	}
}

func dvEnv() dialogs.Env {
	r, _ := keys.Resolve(keys.Defaults(), nil)
	return dialogs.Env{Keys: r}
}

// dvOpen returns a viewer that loaded dvFiles for session s1.
func dvOpen(t *testing.T) (*DiffViewer, dialogs.Env) {
	t.Helper()
	v := NewDiffViewer(DiffOptions{Profile: plain, Marks: timeline.NewReviewMarks()})
	env := dvEnv()
	v.Render(env, 100, 24)
	out := v.Enter(env, "s1")
	if len(out.Effects) != 1 || out.Effects[0].Kind != EffDiffLoad {
		t.Fatalf("Enter effects = %+v", out.Effects)
	}
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: dvFiles()})
	v.Render(env, 100, 24)
	return v, env
}

func press(v *DiffViewer, env dialogs.Env, key string) DiffOutcome {
	return v.Key(env, ck(key))
}

func TestDiffViewerTreeGroupsAndCounts(t *testing.T) {
	v, env := dvOpen(t)
	got := dvText(v.Render(env, 100, 24))
	for _, want := range []string{"internal/a/", "b.go", "c.go", "README.md", "+3 -1", "+9 -0", "binary", "0/4"} {
		if !strings.Contains(got, want) {
			t.Errorf("screen lacks %q:\n%s", want, got)
		}
	}
	// tree order: directories first, then files by name
	files := v.Files()
	want := []string{"internal/a/b.go", "internal/a/c.go", "README.md", "img.png"}
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("tree order %v, want %v", files, want)
	}
	if v.Selected() != "internal/a/b.go" {
		t.Fatalf("selected %q", v.Selected())
	}
}

func TestDiffViewerHunkHeadersAndLayoutByWidth(t *testing.T) {
	v, env := dvOpen(t)
	if v.Split(100) || !v.Split(120) {
		t.Fatal("unified below 120 columns and split from 120")
	}
	if got := dvText(v.Render(env, 100, 24)); !strings.Contains(got, "@@ -10,4 +10,4 @@") || strings.Contains(got, "│ ") && strings.Contains(got, " │ ctx") {
		t.Fatalf("unified screen:\n%s", got)
	}
	wide := dvText(v.Render(env, 140, 24))
	if !strings.Contains(wide, "@@ -10,4 +10,4 @@") || !strings.Contains(wide, " │ ") {
		t.Fatalf("split screen:\n%s", wide)
	}
	press(v, env, "v")
	if v.Split(140) {
		t.Fatal("toggle-view should switch the wide layout to unified")
	}
	press(v, env, "v")
	if !v.Split(140) {
		t.Fatal("second toggle should return to split")
	}
}

func TestDiffViewerHunkJump(t *testing.T) {
	v, env := dvOpen(t)
	want := timeline.Hunks(dvFiles()[0].Patch) // unified rows 0, 5, 10
	press(v, env, "]")
	if v.Top() != want[1] {
		t.Fatalf("first ] top = %d, want %d", v.Top(), want[1])
	}
	press(v, env, "]")
	press(v, env, "]") // no further hunk
	if v.Top() != want[2] {
		t.Fatalf("top = %d, want last hunk %d", v.Top(), want[2])
	}
	press(v, env, "[")
	if v.Top() != want[1] {
		t.Fatalf("[ top = %d", v.Top())
	}
	press(v, env, "[")
	press(v, env, "[") // at the first hunk: unchanged
	if v.Top() != want[0] {
		t.Fatalf("top = %d, want %d", v.Top(), want[0])
	}
}

func TestDiffViewerFileJumpAndEnds(t *testing.T) {
	v, env := dvOpen(t)
	press(v, env, "]")
	press(v, env, "n")
	if v.Selected() != "internal/a/c.go" || v.Top() != 0 {
		t.Fatalf("n: %q top %d", v.Selected(), v.Top())
	}
	press(v, env, "alt+down")
	press(v, env, "n")
	press(v, env, "n")
	if v.Selected() != "img.png" {
		t.Fatalf("selected %q at the end", v.Selected())
	}
	press(v, env, "p")
	press(v, env, "alt+up")
	press(v, env, "p")
	press(v, env, "p")
	if v.Selected() != "internal/a/b.go" {
		t.Fatalf("selected %q at the start", v.Selected())
	}
}

func TestDiffViewerScrollKeys(t *testing.T) {
	v, env := dvOpen(t)
	v.Render(env, 100, 12) // 10 body rows
	total := len(timeline.RenderDiffMode(dvFiles()[0].Patch, 70, false, plain))
	press(v, env, "j")
	press(v, env, "j")
	press(v, env, "k")
	if v.Top() != 1 {
		t.Fatalf("top %d after j j k", v.Top())
	}
	press(v, env, "pgdn")
	if v.Top() != 11 {
		t.Fatalf("page down: top %d", v.Top())
	}
	press(v, env, "ctrl+u")
	if v.Top() != 6 {
		t.Fatalf("half up: top %d", v.Top())
	}
	press(v, env, "ctrl+d")
	press(v, env, "pgup")
	if v.Top() != 1 {
		t.Fatalf("top %d", v.Top())
	}
	press(v, env, "G")
	if v.Top() != total-10 {
		t.Fatalf("last: top %d, want %d", v.Top(), total-10)
	}
	for i := 0; i < total+5; i++ {
		press(v, env, "j")
	}
	if v.Top() != total-1 {
		t.Fatalf("down clamps to the last row: %d", v.Top())
	}
	press(v, env, "g")
	press(v, env, "g") // the Key_Sequence `g g` goes to the first row (Requirement 22.56)
	if v.Top() != 0 {
		t.Fatalf("g g goes to the first row: %d", v.Top())
	}
	press(v, env, "k")
	if v.Top() != 0 {
		t.Fatalf("up clamps to the first row: %d", v.Top())
	}
	// the global up and down actions scroll as well
	v.Action(env, keys.ActHistoryNext)
	if v.Top() != 1 {
		t.Fatalf("down action: top %d", v.Top())
	}
}

func TestDiffViewerToggles(t *testing.T) {
	v, env := dvOpen(t)
	press(v, env, "b")
	if v.TreeShown() || strings.Contains(dvText(v.Render(env, 100, 24)), "README.md") {
		t.Fatal("tree should be hidden")
	}
	press(v, env, "b")
	press(v, env, "s")
	if !v.AllFiles() {
		t.Fatal("single-patch toggle should show all files")
	}
	all := dvText(v.Render(env, 100, 60))
	for _, p := range []string{"── internal/a/b.go", "── README.md", "── img.png"} {
		if !strings.Contains(all, p) {
			t.Errorf("all-files view lacks %q:\n%s", p, all)
		}
	}
	press(v, env, "n") // jumps to the next file start in the concatenation
	if v.Selected() != "internal/a/c.go" || v.Top() == 0 {
		t.Fatalf("all-files next file: %q top %d", v.Selected(), v.Top())
	}
	press(v, env, "s")
	if v.AllFiles() {
		t.Fatal("second toggle should return to one file")
	}
	press(v, env, "f")
	rows := v.Render(env, 100, 24)
	if !v.FullScreen() || len(rows) != 24 || strings.Contains(dvText(rows), "reviewed") {
		t.Fatalf("full screen should drop the header:\n%s", dvText(rows))
	}
	press(v, env, "f")
	if v.FullScreen() {
		t.Fatal("second full-screen press should leave it")
	}
}

func TestDiffViewerSourceSwitchKeepsPath(t *testing.T) {
	v, env := dvOpen(t)
	press(v, env, "n")
	press(v, env, "n") // README.md
	// No user message: the Last turn source is empty without a request.
	out := press(v, env, "d")
	if v.Source() != SourceLastTurn || len(out.Effects) != 0 {
		t.Fatalf("source %v effects %v", v.Source(), out.Effects)
	}
	if got := dvText(v.Render(env, 100, 24)); !strings.Contains(got, "Last turn") || !strings.Contains(got, DiffNoTurnText) {
		t.Fatalf("last turn screen:\n%s", got)
	}
	// With a user message the request carries its id.
	st := store.State{Sessions: map[string]*store.SessionState{"s1": {
		Order: []string{"m1", "m2", "m3"},
		Messages: map[string]*store.MessageState{
			"m1": {Meta: wire.Message{ID: "m1", Role: "user"}},
			"m2": {Meta: wire.Message{ID: "m2", Role: "assistant"}},
			"m3": {Meta: wire.Message{ID: "m3", Role: "assistant"}},
		}}}}
	env.State = st
	press(v, env, "d") // back to Session
	if v.Source() != SourceSession {
		t.Fatal("source should cycle back")
	}
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: dvFiles()})
	out = press(v, env, "d")
	if len(out.Effects) != 1 || out.Effects[0].Args["message_id"] != "m1" || out.Effects[0].Args["source"] != "last" {
		t.Fatalf("last turn effect %+v", out.Effects)
	}
	// An older answer is ignored; the current one keeps the selected path when present.
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceLastTurn, Req: v.req - 1, Files: nil})
	if !v.Loading() {
		t.Fatal("a stale answer must not end the load")
	}
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceLastTurn, Req: v.req, Files: dvFiles()[:2]})
	if v.Selected() != "README.md" {
		t.Fatalf("selected %q, want the kept path README.md", v.Selected())
	}
	press(v, env, "d")
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: dvFiles()[2:]})
	if v.Selected() != "internal/a/c.go" {
		t.Fatalf("selected %q when the path is missing: want the first file", v.Selected())
	}
}

func TestDiffViewerReviewMarks(t *testing.T) {
	v, env := dvOpen(t)
	press(v, env, "m")
	press(v, env, "n")
	press(v, env, "n")
	press(v, env, "m")
	got := dvText(v.Render(env, 100, 24))
	if !strings.Contains(got, "2/4") || strings.Count(got, "✓") < 2 {
		t.Fatalf("two marks expected:\n%s", got)
	}
	if m, n := v.Marked(); m != 2 || n != 4 {
		t.Fatalf("Marked = %d/%d", m, n)
	}
	press(v, env, "m") // toggling twice restores
	if m, _ := v.Marked(); m != 1 {
		t.Fatalf("marks after untoggle = %d", m)
	}
	// a changed diff drops the mark on reload
	files := dvFiles()
	files[0].Patch += "@@ -90,1 +90,1 @@\n-q\n+r\n"
	runDiffAction(v, env, keys.ActDiffReload)
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req, Files: files})
	if m, _ := v.Marked(); m != 0 {
		t.Fatalf("marks after the diff changed = %d, want 0", m)
	}
	// marks are kept per source
	press(v, env, "m")
	press(v, env, "d")
	if m, _ := v.Marked(); m != 0 {
		t.Fatalf("the other source has %d marks", m)
	}
}

func TestDiffViewerHelpAndClose(t *testing.T) {
	v, env := dvOpen(t)
	out := press(v, env, "?")
	if len(out.Msgs) != 1 {
		t.Fatalf("help msgs %v", out.Msgs)
	}
	if o, ok := out.Msgs[0].(store.DialogOpened); !ok || o.Dialog.Kind != KindDiffHelp {
		t.Fatalf("help msg %#v", out.Msgs[0])
	}
	f, ok := Lookup(KindDiffHelp)
	if !ok {
		t.Fatal("help dialog is not registered")
	}
	e := f(env, store.DialogState{Kind: KindDiffHelp})
	text := strings.Join(e.Dialog.Render(60, 30), "\n")
	for _, d := range diffActions {
		if !strings.Contains(text, d.label) {
			t.Errorf("help lacks %q", d.label)
		}
	}
	if !strings.Contains(text, "]") || !strings.Contains(text, "alt+down") {
		t.Errorf("help should show the current keys:\n%s", text)
	}
	if r := e.Dialog.Key(ck("q")); !r.Done {
		t.Error("q should close the help dialog")
	}
	if r := e.Dialog.Key(ck("esc")); !r.Done {
		t.Error("esc should close the help dialog")
	}
	for _, key := range []string{"esc", "q"} {
		out = press(v, env, key)
		nav, ok := out.Msgs[0].(store.Navigate)
		if !ok || nav.Route.Kind != store.RouteSession || nav.Route.SessionID != "s1" {
			t.Fatalf("%s: close msg %#v", key, out.Msgs)
		}
	}
}

func TestDiffViewerRebindableKeys(t *testing.T) {
	r, diags := keys.Resolve(keys.Defaults(), map[keys.Action][]string{keys.ActDiffHunkNext: {"x"}})
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v", diags)
	}
	v, _ := dvOpen(t)
	env := dialogs.Env{Keys: r}
	v.Key(env, ck("]"))
	if v.Top() != 0 {
		t.Fatal("the old key should no longer jump")
	}
	v.Key(env, ck("x"))
	if v.Top() == 0 {
		t.Fatal("the rebound key should jump")
	}
}

func TestDiffViewerErrorAndEmptyStates(t *testing.T) {
	v := NewDiffViewer(DiffOptions{Profile: plain, Marks: timeline.NewReviewMarks()})
	env := dvEnv()
	v.Enter(env, "s1")
	if got := dvText(v.Render(env, 80, 12)); !strings.Contains(got, DiffLoadingText) {
		t.Fatalf("loading:\n%s", got)
	}
	v.Message(env, DiffFailed{Session: "s1", Source: SourceSession, Req: v.req, Err: "boom"})
	if got := dvText(v.Render(env, 80, 12)); !strings.Contains(got, "boom") || !strings.Contains(got, "retry") {
		t.Fatalf("error:\n%s", got)
	}
	out := runDiffAction(v, env, keys.ActDiffReload)
	if len(out.Effects) != 1 || v.Error() != "" {
		t.Fatal("r should retry")
	}
	v.Message(env, DiffLoaded{Session: "s1", Source: SourceSession, Req: v.req})
	if got := dvText(v.Render(env, 80, 12)); !strings.Contains(got, DiffNoFilesText) || !strings.Contains(got, "0/0") {
		t.Fatalf("empty:\n%s", got)
	}
	// every key is harmless without files
	for _, k := range []string{"]", "[", "n", "p", "m", "G", "ctrl+d", "s", "v"} {
		press(v, env, k)
	}
	v.Render(env, 80, 12)
}

func TestDiffViewerRenderSizes(t *testing.T) {
	v, env := dvOpen(t)
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {50, 5}, {20, 3}, {1, 1}} {
		rows := v.Render(env, sz[0], sz[1])
		if len(rows) != sz[1] {
			t.Errorf("%v: %d rows", sz, len(rows))
		}
		for _, r := range rows {
			if w := len([]rune(dvANSI.ReplaceAllString(r, ""))); w > sz[0] {
				t.Errorf("%v: row wider than %d: %q", sz, sz[0], r)
			}
		}
	}
}

func TestBuildDiffTreeCollapsesChains(t *testing.T) {
	files := []wire.FileChange{{Path: "a/b/c/x.go"}, {Path: "a/b/c/y.go"}, {Path: "z.go"}, {Path: "a/q.go"}}
	rows, order := BuildDiffTree(files)
	var names []string
	for _, r := range rows {
		names = append(names, strings.Repeat(" ", r.Depth)+r.Name)
	}
	want := "a| b/c|  x.go|  y.go| q.go|z.go"
	if got := strings.Join(names, "|"); got != want {
		t.Fatalf("tree %q, want %q", got, want)
	}
	if len(order) != 4 || order[0] != 0 {
		t.Fatalf("order %v", order)
	}
}

// runDiffAction runs a Diff_Viewer action that has no default chord.
func runDiffAction(v *DiffViewer, env dialogs.Env, a keys.Action) DiffOutcome {
	out, _ := v.Action(env, a)
	return out
}
