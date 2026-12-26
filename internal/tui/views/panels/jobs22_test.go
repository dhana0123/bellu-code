package panels

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func jobCounts(t *rapid.T) [JobTabCount]JobCount {
	var c [JobTabCount]JobCount
	for i := range c {
		c[i].Items = rapid.IntRange(0, 4).Draw(t, "items")
		c[i].Busy = rapid.IntRange(0, c[i].Items).Draw(t, "busy")
	}
	return c
}

// Feature: bellu-code-tui, Property 98: Composer job tab selection is valid
//
// **Validates: Requirements 22.51, 22.52**
func TestPropJobTabSelectionIsValid(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		c := jobCounts(t)
		tabs, act := JobTabs(c, JobTab(rapid.IntRange(0, JobTabCount-1).Draw(t, "active")))
		for _, tb := range tabs {
			if c[tb].Items == 0 {
				t.Fatalf("tab %s listed without items", tb.Name())
			}
		}
		want := 0
		for _, x := range c {
			if x.Items > 0 {
				want++
			}
		}
		if len(tabs) != want {
			t.Fatalf("%d tabs listed, %d have items", len(tabs), want)
		}
		def := DefaultJobTab(c)
		first := JobSubagents
		found := false
		for _, tb := range []JobTab{JobSubagents, JobJobs, JobShells, JobTerminals} {
			if c[tb].Busy > 0 && c[tb].Items > 0 {
				first, found = tb, true
				break
			}
		}
		if !found {
			first = JobSubagents
		}
		if def != first {
			t.Fatalf("default %s, want %s", def.Name(), first.Name())
		}
		if len(tabs) == 0 {
			return
		}
		in := false
		for _, tb := range tabs {
			in = in || tb == act
		}
		if !in {
			t.Fatalf("active %s is not listed", act.Name())
		}
		cur := act
		steps := rapid.IntRange(0, 20).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			dir := rapid.SampledFrom([]int{-1, 1}).Draw(t, "dir")
			cur = StepJobTab(tabs, cur, dir)
			ok := false
			for _, tb := range tabs {
				ok = ok || tb == cur
			}
			if !ok {
				t.Fatalf("stepped to %s outside the list", cur.Name())
			}
		}
		back := act
		for i := 0; i < len(tabs); i++ {
			back = StepJobTab(tabs, back, 1)
		}
		if back != act {
			t.Fatalf("%d steps right ended on %s, started on %s", len(tabs), back.Name(), act.Name())
		}
	})
}

func TestJobTabsDisplayOrder(t *testing.T) {
	var c [JobTabCount]JobCount
	for i := range c {
		c[i].Items = 1
	}
	tabs, _ := JobTabs(c, JobSubagents)
	var got []string
	for _, tb := range tabs {
		got = append(got, tb.Name())
	}
	want := []string{"Subagents", "Shells", "Jobs", "Terminals"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

func jobsFixture() JobsView {
	ex := 0
	var v JobsView
	v[JobSubagents] = SubagentItems([]api.BackgroundChild{{SessionID: "c1", Agent: "explore"}, {SessionID: "c2"}})
	v[JobShells] = ShellItems([]api.ShellInfo{
		{ID: "sh1", Command: "sleep 9", Status: "running"},
		{ID: "sh2", Command: "ls", Status: "exited", ExitCode: &ex},
	}, time.Unix(100, 0))
	return v
}

func TestHandleJobKeyStepsSelectsAndActs(t *testing.T) {
	ResetJobTabs()
	defer ResetJobTabs()
	UpdateJobTabs("s", func(s *JobTabsState) { s.Open = true })
	v := jobsFixture()
	if r := HandleJobKey("s", v, ck("x")); r.Consumed {
		t.Fatal("a typing key was consumed")
	}
	if r := HandleJobKey("s", v, ck("down")); !r.Consumed || JobTabsOf("s").Cursor[JobSubagents] != 1 {
		t.Fatalf("down: %+v cursor %v", r, JobTabsOf("s").Cursor)
	}
	r := HandleJobKey("s", v, ck("ctrl+d"))
	if r.Op != JobOpInterrupt || r.Item.ID != "c2" {
		t.Fatalf("ctrl+d on a subagent: %+v", r)
	}
	if r := HandleJobKey("s", v, ck("ctrl+d")); r.Op != JobOpNone {
		t.Fatalf("a second interrupt while one is in flight: %+v", r)
	}
	HandleJobKey("s", v, ck("right"))
	if JobTabsOf("s").Active != JobShells {
		t.Fatalf("right went to %s", JobTabsOf("s").Active.Name())
	}
	if r := HandleJobKey("s", v, ck("ctrl+d")); r.Op != JobOpKill || r.Item.ID != "sh1" {
		t.Fatalf("ctrl+d on a running shell: %+v", r)
	}
	HandleJobKey("s", v, ck("down"))
	if r := HandleJobKey("s", v, ck("ctrl+d")); r.Op != JobOpNone {
		t.Fatalf("kill on an exited shell: %+v", r)
	}
	if r := HandleJobKey("s", v, ck("enter")); r.Op != JobOpOpen || r.Tab != JobShells || r.Item.ID != "sh2" {
		t.Fatalf("enter: %+v", r)
	}
	HandleJobKey("s", v, ck("left"))
	HandleJobKey("s", v, ck("left"))
	if JobTabsOf("s").Active != JobShells {
		t.Fatalf("two lefts from Shells with two tabs: %s", JobTabsOf("s").Active.Name())
	}
	if r := HandleJobKey("s", v, ck("esc")); r.Op != JobOpClose || JobTabsOf("s").Open {
		t.Fatalf("esc: %+v open=%v", r, JobTabsOf("s").Open)
	}
	if r := HandleJobKey("s", v, ck("right")); r.Consumed {
		t.Fatal("keys consumed after the row closed")
	}
}

func TestToggleAndLoadSelectDefaultTab(t *testing.T) {
	ResetJobTabs()
	defer ResetJobTabs()
	open, load := ToggleJobTabs("s")
	if !open || load.Kind != EffJobsLoad || load.Args["session_id"] != "s" {
		t.Fatalf("open=%v load=%+v", open, load)
	}
	req := JobTabsOf("s").Req
	ApplyJobsLoaded(JobsLoaded{Session: "s", Req: req - 1, Data: api.JobsData{}}, nil) // stale
	if JobTabsOf("s").Loaded {
		t.Fatal("a stale answer was applied")
	}
	ApplyJobsLoaded(JobsLoaded{Session: "s", Req: req, Data: api.JobsData{
		Shells: []api.ShellInfo{{ID: "sh", Command: "make", Status: "running"}},
	}}, (*store.SessionState)(nil))
	if st := JobTabsOf("s"); !st.Loaded || st.Active != JobShells {
		t.Fatalf("loaded=%v active=%s", st.Loaded, st.Active.Name())
	}
	if open, load := ToggleJobTabs("s"); open || load.Kind != "" {
		t.Fatalf("second toggle: open=%v load=%+v", open, load)
	}
}
