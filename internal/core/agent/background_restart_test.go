package agent_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// restartEnv is one database shared by two server processes.
type restartEnv struct {
	db       *sql.DB
	st       *session.Store
	parentID string
}

func newRestartEnv(t *testing.T) restartEnv {
	t.Helper()
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	st := session.NewStore(db, nil)
	p, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1", Model: &session.ModelRef{ProviderID: "fake", ModelID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	return restartEnv{db: db, st: st, parentID: p.ID}
}

// host is one process's subagent host.
func (e restartEnv) host(p provider.Provider, instance string, n *notices) *agent.SubagentHost {
	return &agent.SubagentHost{
		Store: e.st, Provider: p, Instance: instance, Notify: n.notify,
		Config: func() config.Config {
			return config.Config{Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent, Description: "helps"}}}
		},
	}
}

func (e restartEnv) owed(t *testing.T) []session.BackgroundChild {
	t.Helper()
	list, err := e.st.BackgroundChildren(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func waitNotice(t *testing.T, n *notices) {
	t.Helper()
	select {
	case <-n.seen:
	case <-time.After(10 * time.Second):
		t.Fatal("no notice")
	}
}

// A background child cut off by a restart is resumed by the next process,
// which delivers its result to the parent exactly once.
func TestBackgroundResultSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	e := newRestartEnv(t)
	first := &notices{seen: make(chan struct{}, 4)}
	b := blockingProvider{started: make(chan struct{})}
	h1 := e.host(b, "proc_a", first)
	res, err := h1.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: e.parentID, Agent: "helper", Prompt: "go", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	<-b.started
	if list := e.owed(t); len(list) != 1 || list[0].SessionID != res.SessionID || list[0].ParentID != e.parentID {
		t.Fatalf("owed = %+v", list)
	}
	// The server stops: the child's turn ends, its claim and owed result stay.
	if err := h1.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := first.list(); len(got) != 0 {
		t.Fatalf("the stopping process delivered: %q", got)
	}
	if len(e.owed(t)) != 1 {
		t.Fatal("owed result dropped at shutdown")
	}
	age(t, e.db, res.SessionID)

	second := &notices{seen: make(chan struct{}, 4)}
	h2 := e.host(fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "child done after restart"}}}), "proc_b", second)
	out := h2.ResumeBackground(ctx)
	if len(out) != 1 || !out[0].Resumed || out[0].Err != nil {
		t.Fatalf("resume = %+v", out)
	}
	if bg := h2.Background(e.parentID); len(bg) != 1 || bg[0].SessionID != res.SessionID {
		t.Fatalf("not watched again: %+v", bg)
	}
	waitNotice(t, second)
	got := second.list()
	if len(got) != 1 || !strings.Contains(got[0], "child done after restart") || !strings.Contains(got[0], res.SessionID) ||
		!strings.HasPrefix(got[0], e.parentID+": ") {
		t.Fatalf("notices = %q", got)
	}
	if len(e.owed(t)) != 0 {
		t.Fatal("owed result kept after delivery")
	}
	// A further start has nothing left to deliver.
	if out := h2.ResumeBackground(ctx); len(out) != 0 {
		t.Fatalf("second resume = %+v", out)
	}
	time.Sleep(50 * time.Millisecond)
	if len(second.list()) != 1 {
		t.Fatal("delivered twice")
	}
}

// A child that finished just before the stop, with its notice lost, is
// delivered at the next start without running again.
func TestBackgroundFinishedResultDeliveredAtStart(t *testing.T) {
	ctx := context.Background()
	e := newRestartEnv(t)
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "finished early"}}})
	n := &notices{seen: make(chan struct{}, 4)}
	h := e.host(p, "proc_a", n)
	// A foreground run completes the child; the row is what a crash between
	// the end and the notice would leave.
	res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: e.parentID, Agent: "helper", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.AddBackgroundChild(ctx, res.SessionID, e.parentID, "helper"); err != nil {
		t.Fatal(err)
	}
	h2 := e.host(p, "proc_b", n)
	out := h2.ResumeBackground(ctx)
	if len(out) != 1 || out[0].Resumed || out[0].Err != nil {
		t.Fatalf("resume = %+v", out)
	}
	waitNotice(t, n)
	if got := n.list(); len(got) != 1 || !strings.Contains(got[0], "finished early") {
		t.Fatalf("notices = %q", got)
	}
	if len(p.Requests()) != 1 {
		t.Fatalf("the finished child ran again: %d requests", len(p.Requests()))
	}
}

// A child stopped with its parent owes nothing, and a child another live
// process runs is left to that process.
func TestBackgroundStoppedOrLiveElsewhereNotDelivered(t *testing.T) {
	ctx := context.Background()
	e := newRestartEnv(t)
	n := &notices{seen: make(chan struct{}, 4)}
	b := blockingProvider{started: make(chan struct{})}
	h := e.host(b, "proc_a", n)
	if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: e.parentID, Agent: "helper", Prompt: "go", Background: true}); err != nil {
		t.Fatal(err)
	}
	<-b.started
	if h.StopChildren(e.parentID) != 1 {
		t.Fatal("not stopped")
	}
	if len(e.owed(t)) != 0 {
		t.Fatal("a stopped child still owes a result")
	}

	b2 := blockingProvider{started: make(chan struct{})}
	h1 := e.host(b2, "proc_a", n)
	res, err := h1.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: e.parentID, Agent: "helper", Prompt: "again", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	<-b2.started
	other := e.host(fake.New(), "proc_b", n)
	if out := other.ResumeBackground(ctx); len(out) != 0 {
		t.Fatalf("took over a live child: %+v", out)
	}
	if !other.IsBackground(ctx, res.SessionID) || other.IsBackground(ctx, e.parentID) {
		t.Fatal("IsBackground wrong")
	}
	h1.StopChildren(e.parentID)
	time.Sleep(50 * time.Millisecond)
	if got := n.list(); len(got) != 0 {
		t.Fatalf("notices = %q", got)
	}
}
