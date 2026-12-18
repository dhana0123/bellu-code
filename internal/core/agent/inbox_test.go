package agent_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// gateTools runs "read" calls; the first call signals started and waits for
// release, so the test can add Inbox items while a step is in progress.
type gateTools struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func newGate() *gateTools {
	return &gateTools{started: make(chan struct{}), release: make(chan struct{})}
}

func (*gateTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "read"}} }

func (g *gateTools) Run(ctx context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	first := false
	g.once.Do(func() { first = true; close(g.started) })
	if first {
		select {
		case <-g.release:
		case <-ctx.Done():
			return agent.ToolOutput{}, ctx.Err()
		}
	}
	return agent.ToolOutput{Text: "ok:" + c.ID}, nil
}

func setupGate(t *testing.T, p provider.Provider, g *gateTools) (*agent.Runner, *session.Store, *event.Bus, string) {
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
	bus := event.New()
	st := session.NewStore(db, bus)
	s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: s.ID, Provider: p, Tools: g})
	return r, st, bus, s.ID
}

func call(id string) fake.Turn {
	return fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: id, Name: "read", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}
}

func say(text string) fake.Turn {
	return fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: text}}}
}

func ask(text string) agent.PromptInput {
	return agent.PromptInput{Text: text, Agent: agent.Agent{Name: "build"}, Model: "fake/m"}
}

func waitIdle(t *testing.T, r *agent.Runner) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

// userTexts returns the text of every user message in the request.
func userTexts(req provider.Request) []string {
	var out []string
	for _, m := range req.Messages {
		if m.Role == provider.RoleUser {
			out = append(out, m.Text)
		}
	}
	return out
}

// storedUsers returns the user message texts of the session in order, with
// their turn ids.
func storedUsers(t *testing.T, st *session.Store, sid string) (texts, turns []string) {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Message.Role != session.RoleUser {
			continue
		}
		var d struct {
			Text string `json:"text"`
		}
		if len(m.Parts) > 0 {
			_ = json.Unmarshal(m.Parts[0].Data, &d)
		}
		texts = append(texts, d.Text)
		turns = append(turns, m.Message.TurnID)
	}
	return texts, turns
}

func TestSteerJoinsAtStepBoundaryAndResetsSteps(t *testing.T) {
	ctx := context.Background()
	// With a step limit of 2 an unsteered turn sends two requests. The steer
	// prompt delivered before step 2 counts steps from 1 again, so three.
	p := fake.New(call("c1"), call("c2"), call("c3"), say("never"))
	g := newGate()
	r, st, bus, sid := setupGate(t, p, g)
	in := ask("first")
	in.Agent.Steps = 2
	first, err := r.Submit(ctx, in, "")
	if err != nil || first.TurnID == "" || first.InboxID == "" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	<-g.started
	steer, err := r.Submit(ctx, ask("change course"), session.DeliverySteer)
	if err != nil || steer.TurnID != "" {
		t.Fatalf("steer = %+v, %v", steer, err)
	}
	close(g.release)
	waitIdle(t, r)

	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	if got := userTexts(reqs[0]); len(got) != 1 {
		t.Fatalf("request 1 users = %q", got)
	}
	if got := userTexts(reqs[1]); len(got) != 2 || got[1] != "change course" {
		t.Fatalf("request 2 users = %q", got)
	}
	// The delivery restarts the count: step 2 is step 1 again, and the
	// wrap-up moves to the third request.
	if reqs[1].ToolChoice != provider.ToolChoiceAuto || reqs[2].ToolChoice != provider.ToolChoiceNone {
		t.Fatalf("tool choices = %q, %q", reqs[1].ToolChoice, reqs[2].ToolChoice)
	}
	texts, turns := storedUsers(t, st, sid)
	if len(texts) != 2 || turns[0] != first.TurnID || turns[1] != first.TurnID {
		t.Fatalf("user messages = %q in turns %q", texts, turns)
	}
	if n := count(bus, event.TypeInboxDelivered); n != 2 {
		t.Fatalf("inbox.delivered = %d", n)
	}
	if n := count(bus, event.TypeTurnStarted); n != 1 {
		t.Fatalf("turn.started = %d", n)
	}
	if n := count(bus, event.TypeSessionIdle); n != 1 {
		t.Fatalf("session.idle = %d", n)
	}
}

func TestQueuedPromptStartsNextTurnAfterCompletion(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), say("one"), say("two"))
	g := newGate()
	r, st, bus, sid := setupGate(t, p, g)
	first, err := r.Submit(ctx, ask("first"), "")
	if err != nil {
		t.Fatal(err)
	}
	<-g.started
	q, err := r.Submit(ctx, ask("later"), session.DeliveryQueue)
	if err != nil || q.TurnID != "" {
		t.Fatalf("queue = %+v, %v", q, err)
	}
	close(g.release)
	waitIdle(t, r)

	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	// The queued prompt is not part of the first turn.
	if got := userTexts(reqs[1]); len(got) != 1 {
		t.Fatalf("request 2 users = %q", got)
	}
	texts, turns := storedUsers(t, st, sid)
	if len(texts) != 2 || texts[1] != "later" || turns[1] == first.TurnID || turns[1] == "" {
		t.Fatalf("user messages = %q in turns %q", texts, turns)
	}
	if n := count(bus, event.TypeTurnStarted); n != 2 {
		t.Fatalf("turn.started = %d", n)
	}
	// One idle at the very end: the chained turn starts without one between.
	if n := count(bus, event.TypeSessionIdle); n != 1 {
		t.Fatalf("session.idle = %d", n)
	}
	if items, _ := st.PendingInbox(ctx, sid); len(items) != 0 {
		t.Fatalf("pending = %+v", items)
	}
}

func TestSteerStartsBeforeOlderQueuedItem(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("x"))
	r, st, _, sid := setupGate(t, p, newGate())
	// Items stored without waking the Runner, as after a parked turn.
	if _, err := st.AddInbox(ctx, session.InboxItem{SessionID: sid, Text: "queued", Delivery: session.DeliveryQueue}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddInbox(ctx, session.InboxItem{SessionID: sid, Text: "steered", Delivery: session.DeliverySteer}); err != nil {
		t.Fatal(err)
	}
	// New input wakes the Runner: the steer item starts the first turn, then
	// each queued item starts a turn of its own, oldest first.
	if _, err := r.Submit(ctx, ask("new"), session.DeliveryQueue); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	texts, turns := storedUsers(t, st, sid)
	want := []string{"steered", "queued", "new"}
	if strings.Join(texts, ",") != strings.Join(want, ",") {
		t.Fatalf("delivery order = %q, want %q", texts, want)
	}
	if turns[0] == turns[1] || turns[1] == turns[2] {
		t.Fatalf("each queued item should start its own turn: %q", turns)
	}
}

func TestAbortParksQueueUntilNewInput(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), say("after"))
	g := newGate()
	r, st, bus, sid := setupGate(t, p, g)
	if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
		t.Fatal(err)
	}
	<-g.started
	parked, err := r.Submit(ctx, ask("parked"), session.DeliveryQueue)
	if err != nil {
		t.Fatal(err)
	}
	r.Abort()
	waitIdle(t, r)
	if n := count(bus, event.TypeTurnStarted); n != 1 {
		t.Fatalf("turn.started after abort = %d", n)
	}
	items, _ := st.PendingInbox(ctx, sid)
	if len(items) != 1 || items[0].ID != parked.InboxID {
		t.Fatalf("pending after abort = %+v", items)
	}
	// New input: the parked item is the oldest queued one and goes first.
	if _, err := r.Submit(ctx, ask("newer"), session.DeliveryQueue); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	texts, _ := storedUsers(t, st, sid)
	if strings.Join(texts, ",") != "first,parked,newer" {
		t.Fatalf("user messages = %q", texts)
	}
}

func TestCancelledItemIsNeverDelivered(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), say("done"))
	g := newGate()
	r, st, bus, sid := setupGate(t, p, g)
	if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
		t.Fatal(err)
	}
	<-g.started
	steer, _ := r.Submit(ctx, ask("steer"), "")
	queued, _ := r.Submit(ctx, ask("queued"), session.DeliveryQueue)
	for _, id := range []string{steer.InboxID, queued.InboxID} {
		if _, err := st.CancelInbox(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	close(g.release)
	waitIdle(t, r)
	texts, _ := storedUsers(t, st, sid)
	if len(texts) != 1 {
		t.Fatalf("user messages = %q", texts)
	}
	if count(bus, event.TypeInboxDelivered) != 1 || count(bus, event.TypeTurnStarted) != 1 {
		t.Fatal("a cancelled item was delivered")
	}
}

func TestSubmitCommitsStagedRevert(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("one"))
	r, st, _, sid := setup(t, p)
	info, err := r.Start(ctx, ask("first"))
	if err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	rv := &agent.Reverter{Store: st}
	if _, err := rv.Revert(ctx, sid, info.MessageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Submit(ctx, ask("again"), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if s, _ := st.GetSession(ctx, sid); s.Revert != nil {
		t.Fatalf("revert still staged: %+v", s.Revert)
	}
	texts, _ := storedUsers(t, st, sid)
	if strings.Join(texts, ",") != "again" {
		t.Fatalf("user messages = %q", texts)
	}
}

func TestResumeDeliversSteerItemsAndOldestQueued(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), say("resumed"), say("next"))
	g := newGate()
	r, st, bus, sid := setupGate(t, p, g)
	if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
		t.Fatal(err)
	}
	<-g.started
	for _, it := range []struct{ text, delivery string }{
		{"q1", session.DeliveryQueue}, {"s1", session.DeliverySteer}, {"q2", session.DeliveryQueue},
	} {
		if _, err := r.Submit(ctx, ask(it.text), it.delivery); err != nil {
			t.Fatal(err)
		}
	}
	// The abort lands before the next step boundary, so s1 stays pending.
	r.Abort()
	waitIdle(t, r)
	if items, _ := st.PendingInbox(ctx, sid); len(items) != 3 {
		t.Fatalf("pending after abort = %+v", items)
	}
	if _, err := r.Resume(ctx, ask("unused")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	texts, turns := storedUsers(t, st, sid)
	// q1 and s1 join the resumed turn in sequence order; q2 starts its own
	// turn after the resumed one completes.
	if strings.Join(texts, ",") != "first,q1,s1,q2" {
		t.Fatalf("user messages = %q", texts)
	}
	if turns[1] != turns[2] || turns[3] == turns[2] || turns[1] == turns[0] {
		t.Fatalf("turns = %q", turns)
	}
	if n := count(bus, event.TypeTurnStarted); n != 3 {
		t.Fatalf("turn.started = %d", n)
	}
}

func TestResumeWithNothingPendingRunsOneMoreStep(t *testing.T) {
	ctx := context.Background()
	fail := fake.Turn{Err: &provider.Error{Provider: "fake", Model: "m", Kind: provider.KindAuth, Message: "denied"}}
	p := fake.New(fail, say("continued"))
	r, st, _, sid := setup(t, p)

	if _, err := r.Resume(ctx, ask("x")); err != agent.ErrNoUserMessage {
		t.Fatalf("resume on empty session = %v", err)
	}
	if _, err := r.Start(ctx, ask("first")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	res, err := r.Resume(ctx, ask("x"))
	if err != nil || res.TurnID == "" || res.InboxID != "" || res.MessageID != "" {
		t.Fatalf("resume = %+v, %v", res, err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	if got := userTexts(reqs[1]); len(got) != 1 || got[0] != "first" {
		t.Fatalf("resumed request users = %q", got)
	}
	if texts, _ := storedUsers(t, st, sid); len(texts) != 1 {
		t.Fatalf("resume added a user message: %q", texts)
	}
	msgs, _ := st.Messages(ctx, sid)
	last := msgs[len(msgs)-1].Message
	if last.Role != session.RoleAssistant || last.TurnID != res.TurnID || last.Outcome != session.OutcomeCompleted {
		t.Fatalf("last message = %+v", last)
	}
}

func TestResumeWhileBusyIsRefused(t *testing.T) {
	ctx := context.Background()
	g := newGate()
	r, _, _, _ := setupGate(t, fake.New(call("c1"), say("done")), g)
	if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
		t.Fatal(err)
	}
	<-g.started
	if _, err := r.Resume(ctx, ask("x")); err != agent.ErrBusy {
		t.Fatalf("resume while busy = %v", err)
	}
	close(g.release)
	waitIdle(t, r)
}
