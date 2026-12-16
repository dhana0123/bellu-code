package agent_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type fakeClock struct{ slept []time.Duration }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.slept = append(c.slept, d)
	return nil
}

func retryRunner(t *testing.T, p provider.Provider, max *int, clk agent.Clock) (*agent.Runner, *session.Store, *event.Bus, string) {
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
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: s.ID, Provider: p, MaxRetries: max, Clock: clk})
	return r, st, bus, s.ID
}

func rateLimited() fake.Turn {
	return fake.Turn{Err: provider.NewError("fake", "m", 429, provider.KindRateLimit, "slow down")}
}

func TestRetryDelaySchedule(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for k, w := range want {
		if got := agent.RetryDelay(k); got != w*time.Second {
			t.Errorf("RetryDelay(%d) = %v, want %v", k, got, w*time.Second)
		}
	}
}

func TestRetrySucceedsAfterFailures(t *testing.T) {
	p := fake.New(rateLimited(), rateLimited(),
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	clk := &fakeClock{}
	r, st, bus, sid := retryRunner(t, p, nil, clk)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	msgs, _ := st.Messages(context.Background(), sid)
	if len(msgs) != 4 { // user + 2 failed attempts + final
		t.Fatalf("messages = %d", len(msgs))
	}
	for _, m := range msgs[1:3] {
		if m.Message.Outcome != "failed" || len(m.Message.Error) != 0 {
			t.Fatalf("retried attempt = %+v", m.Message)
		}
	}
	if msgs[3].Message.Outcome != "completed" {
		t.Fatalf("final = %+v", msgs[3].Message)
	}
	if len(clk.slept) != 2 || clk.slept[0] != time.Second || clk.slept[1] != 2*time.Second {
		t.Fatalf("delays = %v", clk.slept)
	}
	if count(bus, event.TypeSessionError) != 0 || count(bus, event.TypeSessionIdle) != 1 {
		t.Fatal("unexpected session events")
	}
}

func TestRetriesUsedUpStoresError(t *testing.T) {
	two := 2
	p := fake.New(rateLimited(), rateLimited(), rateLimited(), rateLimited())
	clk := &fakeClock{}
	r, st, bus, sid := retryRunner(t, p, &two, clk)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	msgs, _ := st.Messages(context.Background(), sid)
	if len(msgs) != 4 { // user + first request + 2 retries
		t.Fatalf("messages = %d", len(msgs))
	}
	if len(msgs[1].Message.Error) != 0 || len(msgs[2].Message.Error) != 0 || len(msgs[3].Message.Error) == 0 {
		t.Fatal("typed error must be stored only on the last attempt")
	}
	if len(clk.slept) != 2 || count(bus, event.TypeSessionError) != 1 || count(bus, event.TypeSessionIdle) != 1 {
		t.Fatalf("delays %v, errors %d", clk.slept, count(bus, event.TypeSessionError))
	}
}

func TestZeroRetriesDoesNotRetry(t *testing.T) {
	zero := 0
	p := fake.New(rateLimited(), rateLimited())
	clk := &fakeClock{}
	r, _, _, _ := retryRunner(t, p, &zero, clk)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	if len(clk.slept) != 0 || len(p.Requests()) != 1 {
		t.Fatalf("delays %v, requests %d", clk.slept, len(p.Requests()))
	}
}
