package app

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

func sessionApp(t *testing.T) (*Headless, *recorder) {
	t.Helper()
	h, rec := newHome(t, Options{})
	srec := &recorder{}
	h.m.reg.Route(store.RouteSession, srec)
	h.m.st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	panels.ResetJobTabs()
	t.Cleanup(panels.ResetJobTabs)
	_ = rec
	return h, srec
}

func TestJobsShowActionTogglesTheRowAndAsksForTheLists(t *testing.T) {
	h, _ := sessionApp(t)
	o := showJobs(h.m, h.m.env(), keys.ActJobsShow)
	if len(o.Effects) != 1 || o.Effects[0].Kind != panels.EffJobsLoad || o.Effects[0].Args["session_id"] != "s1" {
		t.Fatalf("effects %+v", o.Effects)
	}
	if !panels.JobTabsOf("s1").Open {
		t.Fatal("the row is not open")
	}
	if o := showJobs(h.m, h.m.env(), keys.ActJobsShow); len(o.Effects) != 0 || panels.JobTabsOf("s1").Open {
		t.Fatalf("second run: %+v open=%v", o.Effects, panels.JobTabsOf("s1").Open)
	}
	h.m.st.Route = store.Route{Kind: store.RouteHome}
	if o := showJobs(h.m, h.m.env(), keys.ActJobsShow); len(o.Effects) != 0 || len(o.Msgs) != 1 {
		t.Fatalf("outside a session: %+v", o)
	}
}

func TestOpenRowTakesTabKeysAndLeavesTyping(t *testing.T) {
	h, srec := sessionApp(t)
	panels.UpdateJobTabs("s1", func(s *panels.JobTabsState) {
		s.Open, s.Loaded = true, true
		s.Data = api.JobsData{
			Children: []api.BackgroundChild{{SessionID: "c1", Agent: "explore"}},
			Shells:   []api.ShellInfo{{ID: "sh1", Command: "make", Status: "running"}},
		}
	})
	h.Send(key("x"))
	if len(srec.forwarded) != 1 {
		t.Fatalf("typing was not forwarded: %v", srec.forwarded)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyRight})
	if panels.JobTabsOf("s1").Active != panels.JobShells {
		t.Fatalf("right: %s", panels.JobTabsOf("s1").Active.Name())
	}
	if len(srec.forwarded) != 1 {
		t.Fatal("right reached the view")
	}
	h.Send(key("esc"))
	if panels.JobTabsOf("s1").Open {
		t.Fatal("esc left the row open")
	}
}

type jobsAPI struct {
	API
	interrupted, killed string
	err                 error
}

func (j *jobsAPI) Jobs(_ context.Context, id string) (api.JobsData, error) {
	return api.JobsData{Children: []api.BackgroundChild{{SessionID: "c1"}}}, j.err
}
func (j *jobsAPI) Interrupt(_ context.Context, id string) error { j.interrupted = id; return j.err }
func (j *jobsAPI) ShellKill(_ context.Context, id string) error { j.killed = id; return j.err }

func TestJobEffectsUseTheCoreOperations(t *testing.T) {
	f := &jobsAPI{}
	r := &Runner{API: f}
	ctx := context.Background()
	out := r.Run(ctx, store.NewEffect(panels.EffJobsLoad, "session_id", "s1", "req", "3"))
	if l, ok := out[0].(panels.JobsLoaded); !ok || l.Req != 3 || len(l.Data.Children) != 1 {
		t.Fatalf("load %+v", out)
	}
	out = r.Run(ctx, store.NewEffect(panels.EffJobInterrupt, "session_id", "s1", "child_id", "c1"))
	if f.interrupted != "c1" || out[0].(panels.JobInterrupted).Err != "" {
		t.Fatalf("interrupt %q %+v", f.interrupted, out)
	}
	out = r.Run(ctx, store.NewEffect(EffJobShellKill, "session_id", "s1", "shell_id", "sh1"))
	if f.killed != "sh1" || out[0].(JobKilled).Err != "" {
		t.Fatalf("kill %q %+v", f.killed, out)
	}
	f.err = errors.New("boom")
	out = r.Run(ctx, store.NewEffect(EffJobShellKill, "session_id", "s1", "shell_id", "sh1"))
	if out[0].(JobKilled).Err != "boom" {
		t.Fatalf("failed kill %+v", out)
	}
}

func TestJobAnswersClearPendingAndReload(t *testing.T) {
	h, _ := sessionApp(t)
	panels.UpdateJobTabs("s1", func(s *panels.JobTabsState) {
		s.Open = true
		s.Pending = map[string]bool{"sh1": true}
	})
	o, ok := jobTabsMessage(h.m, h.m.env(), JobKilled{Session: "s1", ShellID: "sh1", Err: "nope"})
	st := panels.JobTabsOf("s1")
	if !ok || st.Pending["sh1"] || st.Notice == "" || len(o.Effects) != 1 || o.Effects[0].Kind != panels.EffJobsLoad {
		t.Fatalf("ok=%v state=%+v effects=%+v", ok, st, o.Effects)
	}
}

func TestEnterOnTabsOpensTheRightTarget(t *testing.T) {
	cases := []struct {
		tab  panels.JobTab
		item panels.JobItem
		kind store.DialogKind
		nav  bool
	}{
		{panels.JobSubagents, panels.JobItem{ID: "c1"}, "", true},
		{panels.JobShells, panels.JobItem{ID: "sh1", Title: "make"}, dialogs.KindShellOutput, false},
		{panels.JobJobs, panels.JobItem{ID: "p", Dialog: &store.DialogState{Kind: dialogs.KindCodeMode}}, dialogs.KindCodeMode, false},
	}
	for _, c := range cases {
		o := jobOpen("s1", panels.JobKeyResult{Tab: c.tab, Item: c.item})
		if len(o.Msgs) != 1 {
			t.Fatalf("%s: %+v", c.tab.Name(), o)
		}
		switch m := o.Msgs[0].(type) {
		case store.Navigate:
			if !c.nav || m.Route.SessionID != "c1" {
				t.Fatalf("%s navigated to %+v", c.tab.Name(), m.Route)
			}
		case store.DialogOpened:
			if m.Dialog.Kind != c.kind {
				t.Fatalf("%s opened %s", c.tab.Name(), m.Dialog.Kind)
			}
		default:
			t.Fatalf("%s: %T", c.tab.Name(), m)
		}
	}
}

func TestDiffMenuEffects(t *testing.T) {
	oldCopy, oldOpen := CopyText, FileOpener
	t.Cleanup(func() { CopyText, FileOpener = oldCopy, oldOpen })
	var copied, opened string
	CopyText = func(s string) error { copied = s; return nil }
	FileOpener = func(p string) error { opened = p; return nil }
	r := &Runner{}
	out := r.Run(context.Background(), store.NewEffect(panels.EffDiffCopyPath, "path", "a/b.go"))
	if copied != "a/b.go" || len(out) != 1 {
		t.Fatalf("copy %q %v", copied, out)
	}
	if out := r.Run(context.Background(), store.NewEffect(panels.EffDiffOpenFile, "path", "/w/a/b.go")); opened != "/w/a/b.go" || len(out) != 0 {
		t.Fatalf("open %q %v", opened, out)
	}
	FileOpener = func(string) error { return errors.New("no opener") }
	out = r.Run(context.Background(), store.NewEffect(panels.EffDiffOpenFile, "path", "/w/a/b.go"))
	if ts, ok := out[0].(store.ToastShown); !ok || ts.Level != store.ToastError {
		t.Fatalf("error toast %+v", out)
	}
}

func TestRightClickOutsideTheDiffViewerIsIgnored(t *testing.T) {
	h, _ := newHome(t, Options{})
	if _, ok := diffMenuMouse(h.m, h.m.env(), tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseRight}); ok {
		t.Fatal("a right click on the Home_View was taken")
	}
	h.m.st.Route = store.Route{Kind: store.RoutePage, Page: "diff", SessionID: "s1"}
	o, ok := diffMenuMouse(h.m, h.m.env(), tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseRight})
	if !ok || len(o.Msgs) != 1 {
		t.Fatalf("ok=%v %+v", ok, o)
	}
	if _, isPtr := o.Msgs[0].(panels.DiffMenuPointer); !isPtr {
		t.Fatalf("%T", o.Msgs[0])
	}
}
