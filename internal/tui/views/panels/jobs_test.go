package panels

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

var jobsNow = time.UnixMilli(1_700_000_000_000)

func jobsTerminal(t *testing.T) *Terminal {
	t.Helper()
	tm := attachedTerminal(t, 70, 10)
	tm.SetClock(func() time.Time { return jobsNow })
	return tm
}

func exitCode(n int) *int { return &n }

func inventory() TasksData {
	return TasksData{
		Children: []api.BackgroundChild{{SessionID: "child1", ParentID: "s1", Agent: "explore"}},
		Shells: []api.ShellInfo{
			{ID: "sh1", SessionID: "s1", Command: "npm run dev", Status: "running", Started: jobsNow.Add(-2 * time.Minute).UnixMilli()},
			{ID: "sh2", SessionID: "s1", Command: "make test", Status: "exited", ExitCode: exitCode(1), Started: jobsNow.Add(-3 * time.Hour).UnixMilli()},
			{ID: "other", SessionID: "s2", Command: "not mine", Status: "running"},
		},
	}
}

func kindsOf(es []store.Effect, k store.EffectKind) int {
	n := 0
	for _, e := range es {
		if e.Kind == k {
			n++
		}
	}
	return n
}

// openShells moves to the Shells tab and answers the inventory request.
func openShells(t *testing.T, tm *Terminal) {
	t.Helper()
	tm.Key(act(keys.ActTerminalTabs))
	tm.Key(ck("right"))
	es := tm.Drain().Effects
	var load *store.Effect
	for i := range es {
		if es[i].Kind == EffLoad {
			load = &es[i]
		}
	}
	if load == nil || load.Args["panel"] != string(KindTasks) || load.Args["session_id"] != "s1" {
		t.Fatalf("Shells tab did not ask for the inventory: %+v", es)
	}
	tm.Update(Loaded{Panel: KindTasks, SessionID: "s1", Req: load.Args["req"], Data: inventory()})
	tm.Key(ck("down")) // leave the tab row
}

func frameOf(tm *Terminal) string { return strings.Join(tm.Render(80, 12), "\n") }

func TestShellsTabListsStatusCommandAndAge(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	out := frameOf(tm)
	for _, want := range []string{"[Shells]", "running   npm run dev  2m", "exited (exit 1)  make test  3h"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "not mine") {
		t.Fatalf("a shell of another session is listed:\n%s", out)
	}
}

func TestKillAsksForConfirmationAndCallsTheCore(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	tm.Key(ck("x"))
	if out := frameOf(tm); !strings.Contains(out, "Kill npm run dev?") {
		t.Fatalf("no confirmation:\n%s", out)
	}
	if es := tm.Drain().Effects; kindsOf(es, EffShellKill) != 0 {
		t.Fatalf("killed before the confirmation: %+v", es)
	}
	tm.Key(ck("n")) // any other key cancels
	if out := frameOf(tm); strings.Contains(out, "Kill npm run dev?") {
		t.Fatal("confirmation still shown")
	}
	tm.Key(ck("x"))
	tm.Key(ck("y"))
	es := tm.Drain().Effects
	if kindsOf(es, EffShellKill) != 1 {
		t.Fatalf("kill effect: %+v", es)
	}
	for _, e := range es {
		if e.Kind == EffShellKill && e.Args["shell_id"] != "sh1" {
			t.Fatalf("killed %q", e.Args["shell_id"])
		}
	}
	// A second x while the kill runs does nothing.
	tm.Key(ck("x"))
	if out := frameOf(tm); strings.Contains(out, "Kill npm run dev?") || !strings.Contains(out, "stopping") {
		t.Fatalf("while stopping:\n%s", out)
	}
	// Success: the inventory is read again to show the updated status.
	tm.Update(ShellKillResult{ShellID: "sh1"})
	es = tm.Drain().Effects
	if kindsOf(es, EffLoad) != 1 {
		t.Fatalf("no reload after the kill: %+v", es)
	}
	killed := inventory()
	killed.Shells[0].Status = "killed"
	tm.Update(Loaded{Panel: KindTasks, SessionID: "s1", Req: "jobs", Data: killed})
	if out := frameOf(tm); !strings.Contains(out, "killed    npm run dev") {
		t.Fatalf("updated status missing:\n%s", out)
	}
}

func TestOnlyRunningShellsCanBeKilled(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	tm.Key(ck("down")) // the exited command
	tm.Key(ck("x"))
	if out := frameOf(tm); strings.Contains(out, "Kill ") {
		t.Fatalf("asked to kill an exited command:\n%s", out)
	}
}

func TestRejectedKillKeepsTheShellListedWithTheCoreMessage(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	tm.Key(ck("x"))
	tm.Key(ck("enter"))
	tm.Drain()
	tm.Update(ShellKillResult{ShellID: "sh1", Err: "shell sh1 is not running"})
	es := tm.Drain().Effects
	if kindsOf(es, EffLoad) != 0 {
		t.Fatalf("reload after a rejection: %+v", es)
	}
	out := frameOf(tm)
	if !strings.Contains(out, "npm run dev") || !strings.Contains(out, "shell sh1 is not running") {
		t.Fatalf("shell dropped or message missing:\n%s", out)
	}
	// A new attempt is possible and clears the message.
	tm.Key(ck("x"))
	tm.Key(ck("y"))
	if out := frameOf(tm); strings.Contains(out, "is not running") {
		t.Fatalf("old message kept:\n%s", out)
	}
}

func TestSubagentsTabOpensTheChildSession(t *testing.T) {
	tm := jobsTerminal(t)
	tm.Key(act(keys.ActTerminalTabs))
	tm.Key(ck("right"))
	tm.Key(ck("right"))
	tm.Drain()
	tm.Update(Loaded{Panel: KindTasks, SessionID: "s1", Req: "jobs", Data: inventory()})
	tm.Key(ck("down"))
	out := frameOf(tm)
	if !strings.Contains(out, "[Subagents]") || !strings.Contains(out, "running   explore  session child1") {
		t.Fatalf("subagents:\n%s", out)
	}
	r := tm.Key(ck("enter"))
	em := tm.Drain()
	if !r.Done || len(em.Msgs) != 1 {
		t.Fatalf("enter: done=%v msgs=%+v", r.Done, em.Msgs)
	}
	nav, ok := em.Msgs[0].(store.Navigate)
	if !ok || nav.Route.Kind != store.RouteSession || nav.Route.SessionID != "child1" {
		t.Fatalf("navigate: %+v", em.Msgs[0])
	}
}

func TestJobTabsShowEmptyAndFailedStates(t *testing.T) {
	tm := jobsTerminal(t)
	tm.Key(act(keys.ActTerminalTabs))
	tm.Key(ck("right"))
	tm.Drain()
	if out := frameOf(tm); !strings.Contains(out, "Loading") {
		t.Fatalf("loading:\n%s", out)
	}
	tm.Update(Loaded{Panel: KindTasks, SessionID: "s1", Req: "jobs", Data: TasksData{}})
	if out := frameOf(tm); !strings.Contains(out, NoShells) {
		t.Fatalf("empty shells:\n%s", out)
	}
	tm.Key(ck("right"))
	if out := frameOf(tm); !strings.Contains(out, NoSubagents) {
		t.Fatalf("empty subagents:\n%s", out)
	}
	tm.Key(ck("down"))
	tm.Key(ck("r"))
	tm.Update(Failed{Panel: KindTasks, SessionID: "s1", Req: "jobs", Err: "boom"})
	if out := frameOf(tm); !strings.Contains(out, "boom") {
		t.Fatalf("failure:\n%s", out)
	}
	// Answers for another request or session change nothing.
	tm.Update(Loaded{Panel: KindTasks, SessionID: "other", Req: "jobs", Data: inventory()})
	tm.Update(Loaded{Panel: KindTasks, SessionID: "s1", Req: "list", Data: inventory()})
	if len(tm.jobs.subs) != 0 {
		t.Fatal("foreign answer applied")
	}
}

func TestEscReturnsFromAJobTabToTheTerminal(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	tm.Key(ck("esc"))
	if tm.top != topTerminals {
		t.Fatal("esc did not return to Terminals")
	}
	tm.Key(ck("l"))
	if es := tm.Drain().Effects; kindsOf(es, EffTermWrite) != 1 {
		t.Fatalf("keys must reach the shell again: %+v", es)
	}
}

func TestAgeLabels(t *testing.T) {
	for in, want := range map[int64]string{0: "", 5_000: "5s", 90_000: "1m", 7_200_000: "2h", 200_000_000: "2d"} {
		started := jobsNow.UnixMilli() - in
		if in == 0 {
			started = 0
		}
		if got := age(jobsNow, started); got != want {
			t.Errorf("age %d = %q, want %q", in, got, want)
		}
	}
}
func TestEnterOnAShellOpensTheShellOutputDialog(t *testing.T) {
	tm := jobsTerminal(t)
	openShells(t, tm)
	tm.Key(ck("down")) // the exited command
	tm.Key(ck("enter"))
	var opened []store.DialogOpened
	for _, m := range tm.Drain().Msgs {
		if d, ok := m.(store.DialogOpened); ok {
			opened = append(opened, d)
		}
	}
	if len(opened) != 1 || opened[0].Dialog.Kind != dialogs.KindShellOutput ||
		opened[0].Dialog.Args["id"] != "sh2" || opened[0].Dialog.Args["command"] != "make test" {
		t.Fatalf("dialog %+v", opened)
	}
}
