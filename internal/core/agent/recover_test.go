package agent_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// beatClock lets a test release one heartbeat at a time.
type beatClock struct{ tick chan struct{} }

func (c *beatClock) Sleep(ctx context.Context, _ time.Duration) error {
	select {
	case <-c.tick:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type claimEnv struct {
	db  *sql.DB
	st  *session.Store
	bus *event.Bus
	sid string
}

func newClaimEnv(t *testing.T, path string) claimEnv {
	t.Helper()
	ctx := context.Background()
	db, err := session.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	st := session.NewStore(db, bus)
	s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	return claimEnv{db: db, st: st, bus: bus, sid: s.ID}
}

func (e claimEnv) runner(p provider.Provider, tools agent.ToolExecutor, instance string, beat agent.Clock) *agent.Runner {
	return agent.NewRunner(agent.Deps{Store: e.st, Bus: e.bus, SessionID: e.sid, Provider: p, Tools: tools,
		Instance: instance, Beat: beat})
}

// age moves the claim heartbeat of sid past session.ClaimStale.
func age(t *testing.T, db *sql.DB, sid string) {
	t.Helper()
	old := time.Now().Add(-session.ClaimStale - time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE session_claim SET heartbeat = ? WHERE session_id = ?`, old, sid); err != nil {
		t.Fatal(err)
	}
}

func claimOf(t *testing.T, st *session.Store, sid string) (session.Claim, bool) {
	t.Helper()
	c, ok, err := st.GetClaim(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	return c, ok
}

// A turn holds the claim while it runs, renews it every beat and releases
// it when it completes.
func TestTurnClaimHeartbeatAndRelease(t *testing.T) {
	e := newClaimEnv(t, filepath.Join(t.TempDir(), "bellu.db"))
	g := newGate()
	beat := &beatClock{tick: make(chan struct{})}
	r := e.runner(fake.New(call("c1"), say("done")), g, "ins_me", beat)
	if _, err := r.Start(context.Background(), ask("go")); err != nil {
		t.Fatal(err)
	}
	<-g.started
	if c, ok := claimOf(t, e.st, e.sid); !ok || c.Instance != "ins_me" || c.Resumes != 0 {
		t.Fatalf("claim while running = %+v %v", c, ok)
	}
	if _, err := e.db.Exec(`UPDATE session_claim SET heartbeat = 0`); err != nil {
		t.Fatal(err)
	}
	select {
	case beat.tick <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("no heartbeat goroutine")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if c, _ := claimOf(t, e.st, e.sid); c.Heartbeat > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("heartbeat not renewed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(g.release)
	waitIdle(t, r)
	if c, ok := claimOf(t, e.st, e.sid); ok {
		t.Fatalf("claim kept after completion: %+v", c)
	}
}

// A user abort releases the claim; a graceful shutdown keeps it, and the
// next process resumes the turn with the synthetic restart message.
func TestAbortReleasesShutdownKeepsAndRecoverResumes(t *testing.T) {
	ctx := context.Background()
	e := newClaimEnv(t, filepath.Join(t.TempDir(), "bellu.db"))
	g := newGate()
	r := e.runner(fake.New(call("c1"), say("done")), g, "ins_me", nil)
	if _, err := r.Start(ctx, ask("go")); err != nil {
		t.Fatal(err)
	}
	<-g.started
	r.Interrupt()
	waitIdle(t, r)
	if _, ok := claimOf(t, e.st, e.sid); ok {
		t.Fatal("claim kept after a user abort")
	}

	g2 := newGate()
	r = e.runner(fake.New(call("c2"), say("done")), g2, "ins_me", nil)
	if _, err := r.Start(ctx, ask("again")); err != nil {
		t.Fatal(err)
	}
	<-g2.started
	if err := r.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	c, ok := claimOf(t, e.st, e.sid)
	if !ok || c.Instance != "ins_me" {
		t.Fatalf("claim after shutdown = %+v %v", c, ok)
	}
	msgs, _ := e.st.Messages(ctx, e.sid)
	turnID := msgs[len(msgs)-1].Message.TurnID

	// A new process: the old claim is fresh until its heartbeat ages.
	p := fake.New(say("resumed"))
	next := e.runner(p, nil, "ins_next", nil)
	if _, err := next.Recover(ctx, ask("")); !errors.Is(err, session.ErrClaimed) {
		t.Fatalf("recover a fresh claim: %v", err)
	}
	age(t, e.db, e.sid)
	got, err := next.Recover(ctx, ask(""))
	if err != nil || got.Failed || got.MessageID == "" || got.TurnID != turnID {
		t.Fatalf("recover = %+v %v (turn %s)", got, err, turnID)
	}
	if c, ok := claimOf(t, e.st, e.sid); !ok || c.Instance != "ins_next" || c.Resumes != 1 {
		t.Fatalf("claim while resumed = %+v %v", c, ok)
	}
	waitIdle(t, next)
	msgs, _ = e.st.Messages(ctx, e.sid)
	restart := msgs[len(msgs)-2]
	if !restart.Message.Synthetic || restart.Message.Role != session.RoleUser || restart.Message.ID != got.MessageID ||
		!strings.Contains(string(restart.Parts[0].Data), "restarted") {
		t.Fatalf("restart message = %+v", restart)
	}
	if last := msgs[len(msgs)-1].Message; last.Outcome != session.OutcomeCompleted || last.TurnID != turnID {
		t.Fatalf("resumed step = %+v", last)
	}
	reqs := p.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if u := userTexts(reqs[0]); len(u) == 0 || !strings.Contains(u[len(u)-1], "restarted") {
		t.Fatalf("users = %v", u)
	}
	if _, ok := claimOf(t, e.st, e.sid); ok {
		t.Fatal("claim kept after the resumed turn completed")
	}
}

// After MaxResumes resumes the turn is failed instead and its claim released.
func TestRecoverBudgetFailsTurn(t *testing.T) {
	ctx := context.Background()
	e := newClaimEnv(t, filepath.Join(t.TempDir(), "bellu.db"))
	if err := e.st.AppendMessage(ctx, session.Message{ID: session.NewMessageID(), SessionID: e.sid,
		Role: session.RoleUser, TurnID: "trn_x"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ClaimSession(ctx, session.Claim{SessionID: e.sid, Instance: "ins_dead", Resumes: session.MaxResumes}); err != nil {
		t.Fatal(err)
	}
	age(t, e.db, e.sid)
	p := fake.New(say("never"))
	r := e.runner(p, nil, "ins_me", nil)
	got, err := r.Recover(ctx, ask(""))
	if err != nil || !got.Failed || got.TurnID != "trn_x" {
		t.Fatalf("recover = %+v %v", got, err)
	}
	if len(p.Requests()) != 0 || r.Busy() {
		t.Fatal("a turn ran after the budget")
	}
	msgs, _ := e.st.Messages(ctx, e.sid)
	last := msgs[len(msgs)-1].Message
	var perr struct{ Kind, Message string }
	_ = json.Unmarshal(last.Error, &perr)
	if last.Outcome != session.OutcomeFailed || perr.Kind != session.KindInterrupted || !strings.Contains(perr.Message, "too often") {
		t.Fatalf("failed message = %+v %s", last, last.Error)
	}
	if _, ok := claimOf(t, e.st, e.sid); ok {
		t.Fatal("claim kept after the budget")
	}
}

// Prompts and resumes for a session another live process runs are refused
// and nothing is stored.
func TestSubmitBusyElsewhere(t *testing.T) {
	ctx := context.Background()
	e := newClaimEnv(t, filepath.Join(t.TempDir(), "bellu.db"))
	if err := e.st.ClaimSession(ctx, session.Claim{SessionID: e.sid, Instance: "ins_other"}); err != nil {
		t.Fatal(err)
	}
	r := e.runner(fake.New(say("x")), nil, "ins_me", nil)
	if _, err := r.Submit(ctx, ask("hi"), ""); !errors.Is(err, session.ErrClaimed) {
		t.Fatalf("submit: %v", err)
	}
	if _, err := r.Resume(ctx, ask("")); !errors.Is(err, session.ErrClaimed) {
		t.Fatalf("resume: %v", err)
	}
	if items, _ := e.st.PendingInbox(ctx, e.sid); len(items) != 0 {
		t.Fatalf("pending = %+v", items)
	}
}

// Every drain settles what an interrupted turn left open before it runs.
func TestDrainSettlesStale(t *testing.T) {
	ctx := context.Background()
	e := newClaimEnv(t, filepath.Join(t.TempDir(), "bellu.db"))
	stale := session.NewMessageID()
	if err := e.st.AppendMessage(ctx, session.Message{ID: stale, SessionID: e.sid, Role: session.RoleAssistant}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpsertPart(ctx, session.Part{ID: session.NewPartID(), MessageID: stale, Type: session.PartTool,
		CallID: "c0", Data: json.RawMessage(`{"tool":"bash","input":{},"status":"running"}`)}); err != nil {
		t.Fatal(err)
	}
	r := e.runner(fake.New(say("ok")), nil, "", nil)
	if _, err := r.Start(ctx, ask("go")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	msgs, _ := e.st.Messages(ctx, e.sid)
	if m := msgs[0]; m.Message.Outcome != session.OutcomeAborted || !strings.Contains(string(m.Parts[0].Data), `"status":"error"`) {
		t.Fatalf("stale step = %+v %s", m.Message, m.Parts[0].Data)
	}
}
