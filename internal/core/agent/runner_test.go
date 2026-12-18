package agent_test

import (
	"context"
	"errors"
	"iter"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type echoTools struct{}

func (echoTools) Specs() []provider.ToolSpec {
	return []provider.ToolSpec{{Name: "read"}, {Name: "write"}}
}
func (echoTools) Run(_ context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	if string(c.Arguments) == `{"bad":true}` {
		return agent.ToolOutput{}, errors.New("bad arguments")
	}
	return agent.ToolOutput{Text: "ok:" + c.ID}, nil
}

func setup(t *testing.T, p provider.Provider, opts ...func(*agent.Deps)) (*agent.Runner, *session.Store, *event.Bus, string) {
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
	d := agent.Deps{Store: st, Bus: bus, SessionID: s.ID, Provider: p, Tools: echoTools{}}
	for _, o := range opts {
		o(&d)
	}
	r := agent.NewRunner(d)
	return r, st, bus, s.ID
}

func count(bus *event.Bus, typ string) int {
	n := 0
	for _, e := range bus.Snapshot() {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func prompt() agent.PromptInput {
	return agent.PromptInput{Text: "hi", Agent: agent.Agent{Name: "build", Tools: map[string]bool{"write": false}}, Model: "fake/m"}
}

func TestToolLoopCompletes(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.TextDelta{Text: "a"}, provider.TextDelta{Text: "b"},
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.ToolCall{ID: "c2", Name: "write", Arguments: []byte(`{}`)},
			provider.ToolCall{ID: "c3", Name: "nope", Arguments: []byte(`{}`)},
			provider.ToolCall{ID: "c4", Name: "read", Arguments: []byte(`{"bad":true}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
	)
	r, st, bus, sid := setup(t, p)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	if len(msgs) != 3 || msgs[1].Message.Outcome != "completed" || msgs[2].Message.Outcome != "completed" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
	if len(msgs[1].Parts) != 6 { // text, 4 tools, finish
		t.Fatalf("parts = %d", len(msgs[1].Parts))
	}
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	var results int
	for _, m := range reqs[1].Messages {
		if m.Role == provider.RoleToolResult {
			results++
			if m.ToolCallID == "c1" && (m.IsError || m.Text != "ok:c1") {
				t.Fatalf("c1 result %+v", m)
			}
			if m.ToolCallID != "c1" && !m.IsError {
				t.Fatalf("%s should be an error result", m.ToolCallID)
			}
		}
	}
	if results != 4 {
		t.Fatalf("results = %d", results)
	}
	if n := count(bus, event.TypeSessionIdle); n != 1 {
		t.Fatalf("idle events = %d", n)
	}
	if r.Busy() {
		t.Fatal("runner still busy")
	}
}

func TestProviderErrorFailsTurn(t *testing.T) {
	p := fake.New(fake.Turn{
		Parts: []provider.Part{provider.TextDelta{Text: "partial"}},
		Err:   &provider.Error{Kind: provider.KindAuth, Status: 401, Message: "no"},
	})
	r, st, bus, sid := setup(t, p)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	msgs, _ := st.Messages(context.Background(), sid)
	a := msgs[1]
	if a.Message.Outcome != "failed" || len(a.Message.Error) == 0 || len(a.Parts) != 1 {
		t.Fatalf("assistant = %+v", a)
	}
	if count(bus, event.TypeSessionError) != 1 || count(bus, event.TypeSessionIdle) != 1 {
		t.Fatal("expected one session.error and one session.idle")
	}
}

type blockingProvider struct{ started chan struct{} }

func (blockingProvider) ID() string             { return "fake" }
func (blockingProvider) NeedsCredentials() bool { return false }
func (b blockingProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		if !yield(provider.TextDelta{Text: "x"}, nil) {
			return
		}
		close(b.started)
		<-ctx.Done()
		yield(nil, ctx.Err())
	}
}

func TestBusyAndAbort(t *testing.T) {
	b := blockingProvider{started: make(chan struct{})}
	r, st, bus, sid := setup(t, b)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	<-b.started
	before, _ := st.Messages(context.Background(), sid)
	// A prompt during a turn is accepted into the Inbox (steer), not refused.
	sub, err := r.Submit(context.Background(), prompt(), "")
	if err != nil || sub.InboxID == "" || sub.TurnID != "" {
		t.Fatalf("busy submit = %+v, %v", sub, err)
	}
	after, _ := st.Messages(context.Background(), sid)
	if len(before) != len(after) {
		t.Fatal("busy prompt added a message before the step boundary")
	}
	if items, _ := st.PendingInbox(context.Background(), sid); len(items) != 1 || items[0].Delivery != session.DeliverySteer {
		t.Fatalf("pending = %+v", items)
	}
	if !r.Abort() {
		t.Fatal("abort found no turn")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	if msgs[1].Message.Outcome != "aborted" || len(msgs[1].Parts) != 1 {
		t.Fatalf("assistant = %+v", msgs[1])
	}
	if count(bus, event.TypeSessionIdle) != 1 || count(bus, event.TypeSessionError) != 0 {
		t.Fatal("unexpected events after abort")
	}
	// The aborted turn parks the item: it stays pending and starts nothing.
	if items, _ := st.PendingInbox(context.Background(), sid); len(items) != 1 {
		t.Fatalf("pending after abort = %+v", items)
	}
	if n := count(bus, event.TypeTurnStarted); n != 1 {
		t.Fatalf("turn.started = %d", n)
	}
}
