package agent_test

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// fakeClock records the waits and moves its time forward by each of them.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	slept []time.Duration
}

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.slept = append(c.slept, d)
	c.now = c.now.Add(d)
	return nil
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now.IsZero() {
		c.now = time.Unix(1_700_000_000, 0)
	}
	return c.now
}

// midJitter makes the jitter factor exactly 1.
func midJitter() float64 { return 0.5 }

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
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: s.ID, Provider: p, MaxRetries: max, Clock: clk, Random: midJitter})
	return r, st, bus, s.ID
}

func rateLimited() fake.Turn {
	return fake.Turn{Err: provider.NewError("fake", "m", 429, provider.KindRateLimit, "slow down")}
}

func retryErr(kind provider.ErrKind) *provider.Error {
	return provider.NewError("fake", "m", 0, kind, "scripted")
}

func TestRetryDelaySchedule(t *testing.T) {
	want := []time.Duration{2, 4, 8, 10, 10, 10}
	for k, w := range want {
		if got := agent.RetryDelay(k); got != w*time.Second {
			t.Errorf("RetryDelay(%d) = %v, want %v", k, got, w*time.Second)
		}
	}
	wantU := []time.Duration{2, 4, 8, 16, 30, 30}
	for k, w := range wantU {
		if got := agent.UnreachableDelay(k); got != w*time.Second {
			t.Errorf("UnreachableDelay(%d) = %v, want %v", k, got, w*time.Second)
		}
	}
}

func TestRetryPolicyJitterBounds(t *testing.T) {
	for _, tc := range []struct {
		u    float64
		want time.Duration
	}{{0, 1600 * time.Millisecond}, {0.5, 2 * time.Second}, {1, 2400 * time.Millisecond}} {
		p := agent.NewRetryPolicy(10, &fakeClock{}, func() float64 { return tc.u })
		d, ok := p.Next(retryErr(provider.KindServer))
		if !ok || d != tc.want {
			t.Errorf("u=%v: delay %v ok %v, want %v", tc.u, d, ok, tc.want)
		}
	}
}

func TestRetryPolicyDefaultBudget(t *testing.T) {
	p := agent.NewRetryPolicy(agent.DefaultMaxRetries, &fakeClock{}, midJitter)
	n := 0
	for {
		if _, ok := p.Next(retryErr(provider.KindServer)); !ok {
			break
		}
		n++
	}
	if agent.DefaultMaxRetries != 10 || n != 10 {
		t.Fatalf("default %d, retries %d", agent.DefaultMaxRetries, n)
	}
	if _, ok := agent.NewRetryPolicy(0, &fakeClock{}, midJitter).Next(retryErr(provider.KindServer)); ok {
		t.Fatal("max_retries 0 must not retry")
	}
	if _, ok := agent.NewRetryPolicy(10, &fakeClock{}, midJitter).Next(retryErr(provider.KindAuth)); ok {
		t.Fatal("auth errors are not retried")
	}
}

func TestRetryPolicyTimeoutsAtMostThree(t *testing.T) {
	p := agent.NewRetryPolicy(10, &fakeClock{}, midJitter)
	n := 0
	for i := 0; i < 6; i++ {
		if _, ok := p.Next(retryErr(provider.KindTimeout)); ok {
			n++
		}
	}
	if n != agent.MaxTimeoutRetries {
		t.Fatalf("timeout retries = %d", n)
	}
	// Other failures still have budget left.
	if _, ok := p.Next(retryErr(provider.KindServer)); !ok {
		t.Fatal("a server error after the timeouts should retry")
	}
}

func TestRetryPolicyRetryAfter(t *testing.T) {
	p := agent.NewRetryPolicy(10, &fakeClock{}, midJitter)
	e := retryErr(provider.KindRateLimit)
	e.RetryAfter = 90 * time.Second
	if d, _ := p.Next(e); d != 90*time.Second {
		t.Fatalf("delay = %v, want the provider's 90s", d)
	}
	e.RetryAfter = time.Hour
	if d, _ := p.Next(e); d != agent.RetryAfterMax {
		t.Fatalf("delay = %v, want the 15 minute cap", d)
	}
	e.RetryAfter = time.Second // shorter than the backoff: backoff wins
	if d, _ := p.Next(e); d != 8*time.Second {
		t.Fatalf("delay = %v, want 8s", d)
	}
}

func TestRetryPolicyUnreachableBudget(t *testing.T) {
	clk := &fakeClock{}
	p := agent.NewRetryPolicy(2, clk, func() float64 { return 1 })
	e := retryErr(provider.KindDropped)
	e.Unreachable = true
	var total time.Duration
	n := 0
	for {
		d, ok := p.Next(e)
		if !ok {
			break
		}
		if d > agent.UnreachableMaxDelay {
			t.Fatalf("gap %v above 30s", d)
		}
		_ = clk.Sleep(context.Background(), d)
		total += d
		n++
	}
	if total > agent.UnreachableWindow || total < agent.UnreachableWindow-agent.UnreachableMaxDelay {
		t.Fatalf("retried for %v over %d attempts", total, n)
	}
	// The general budget of 2 is untouched.
	for i := 0; i < 2; i++ {
		if _, ok := p.Next(retryErr(provider.KindServer)); !ok {
			t.Fatalf("general retry %d refused", i+1)
		}
	}
}

func TestNoNetworkPathClassified(t *testing.T) {
	err := provider.FromTransport("p", "m", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}})
	pe, ok := err.(*provider.Error)
	if !ok || !pe.Unreachable || !pe.Retryable {
		t.Fatalf("err = %#v", err)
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
	if len(msgs) != 4 { // user + 2 failed attempts + final; no output, so no continue message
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
	if len(clk.slept) != 2 || clk.slept[0] != 2*time.Second || clk.slept[1] != 4*time.Second {
		t.Fatalf("delays = %v", clk.slept)
	}
	if count(bus, event.TypeSessionError) != 0 || count(bus, event.TypeSessionIdle) != 1 {
		t.Fatal("unexpected session events")
	}
}

func TestRetryPublishesSessionRetry(t *testing.T) {
	p := fake.New(rateLimited(), fake.Ended(provider.FinishStop, "ok"))
	clk := &fakeClock{}
	r, st, bus, sid := retryRunner(t, p, nil, clk)
	start := clk.Now()
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	msgs, _ := st.Messages(context.Background(), sid)
	var got []json.RawMessage
	for _, e := range bus.Snapshot() {
		if e.Type == event.TypeSessionRetry {
			got = append(got, e.Data)
		}
	}
	if len(got) != 1 {
		t.Fatalf("session.retry events = %d", len(got))
	}
	var d struct {
		SessionID string         `json:"session_id"`
		MessageID string         `json:"message_id"`
		Attempt   int            `json:"attempt"`
		DelayMS   int64          `json:"delay_ms"`
		At        int64          `json:"at"`
		Error     provider.Error `json:"error"`
	}
	if err := json.Unmarshal(got[0], &d); err != nil {
		t.Fatal(err)
	}
	if d.SessionID != sid || d.MessageID != msgs[1].Message.ID || d.Attempt != 1 || d.DelayMS != 2000 ||
		d.At != start.Add(2*time.Second).UnixMilli() || d.Error.Kind != provider.KindRateLimit {
		t.Fatalf("payload = %+v", d)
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

func TestTimeoutRetriedThreeTimes(t *testing.T) {
	p := fake.New(fake.Turn{Err: retryErr(provider.KindTimeout)})
	clk := &fakeClock{}
	r, _, _, _ := retryRunner(t, p, nil, clk)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	if len(clk.slept) != 3 || len(p.Requests()) != 4 {
		t.Fatalf("delays %v, requests %d", clk.slept, len(p.Requests()))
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
func TestRetryPolicyQuotaIsNotRetried(t *testing.T) {
	p := agent.NewRetryPolicy(10, &fakeClock{}, midJitter)
	e := provider.FromBody("openai", "m", 429, "You exceeded your current quota", `{"error":{"code":"insufficient_quota"}}`)
	if _, ok := p.Next(e); ok {
		t.Fatal("a quota error must not be retried")
	}
	if _, ok := p.Next(provider.FromStatus("openai", "m", 429, "slow down")); !ok {
		t.Fatal("a rate limit must be retried")
	}
}
