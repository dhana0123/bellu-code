package agent_test

import (
	"context"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// splitProvider sends summary requests to sum and step requests to main, so
// that a background summary does not take a step's scripted turn.
type splitProvider struct {
	main, sum provider.Provider
}

func (splitProvider) ID() string             { return fake.ID }
func (splitProvider) NeedsCredentials() bool { return false }

func (p splitProvider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	if len(req.System) == 1 && strings.HasPrefix(req.System[0], "You summarise") {
		return p.sum.Stream(ctx, req)
	}
	return p.main.Stream(ctx, req)
}

// stallingSummary answers every request only when ctx ends and counts the
// requests and the cancellations it saw.
type stallingSummary struct {
	calls, cancelled atomic.Int32
	// started is closed by the first request.
	started chan struct{}
}

func (*stallingSummary) ID() string             { return fake.ID }
func (*stallingSummary) NeedsCredentials() bool { return false }

func (b *stallingSummary) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		if b.calls.Add(1) == 1 {
			close(b.started)
		}
		<-ctx.Done()
		b.cancelled.Add(1)
		yield(nil, ctx.Err())
	}
}

// measuredReply answers text and reports a prompt of input tokens.
func measuredReply(text string, input int) fake.Turn {
	return fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: text}, provider.Finish{Reason: provider.FinishStop, InputTokens: input}}}
}

func precomputeOn(d *agent.Deps) {
	d.Compaction = &agent.CompactionSettings{Auto: true, Precompute: true}
}

// runWindow sends each text as a prompt on a window of 1,000 tokens
// (Ceiling 850) and waits for its turn and its background summary.
func runWindow(t *testing.T, r *agent.Runner, texts ...string) {
	t.Helper()
	for _, text := range texts {
		in := ask(text)
		in.ContextLimit = 1000
		if _, err := r.Start(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, r)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := r.WaitPrecompute(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func lastMainText(p *fake.Provider) string {
	reqs := p.Requests()
	var s []string
	for _, m := range reqs[len(reqs)-1].Messages {
		s = append(s, m.Text)
	}
	return strings.Join(s, "|")
}

func TestPrecomputeStart(t *testing.T) {
	for _, c := range []struct {
		ceiling float64
		cycle   int
		want    float64
	}{
		{170_000, 10_000, 110_000}, // the fixed lead
		{850, 10, 430},             // half the distance on a small window
		{84_000, 0, 42_000},
	} {
		if got := agent.PrecomputeStart(c.ceiling, c.cycle); got != c.want {
			t.Errorf("PrecomputeStart(%v, %d) = %v, want %v", c.ceiling, c.cycle, got, c.want)
		}
	}
}

// The background summary starts once the estimate passes the start point
// (430 here) and replaces the summary request when compaction is due.
func TestPrecomputeSummaryIsUsedWhenDue(t *testing.T) {
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), measuredReply("c", 900), say("done"))
	sum := fake.New(say("PRE"))
	r, _, bus, _ := setup(t, splitProvider{main, sum}, precomputeOn)

	runWindow(t, r, "one")
	if n := len(sum.Requests()); n != 0 {
		t.Fatalf("summary requests before the start point = %d", n)
	}
	// The session goes idle after "two" with 500 tokens: past the start point.
	runWindow(t, r, "two", "three")
	reqs := sum.Requests()
	if len(reqs) != 1 {
		t.Fatalf("background summary requests = %d, want 1", len(reqs))
	}
	// It covers the messages before the latest response.
	var covered []string
	for _, m := range reqs[0].Messages {
		covered = append(covered, m.Text)
	}
	if got := strings.Join(covered, "|"); !strings.Contains(got, "two") || strings.Contains(got, "three") {
		t.Fatalf("background summary covers %q", got)
	}
	runWindow(t, r, "four")
	if n := len(sum.Requests()); n != 1 {
		t.Fatalf("summary requests = %d, want the held one only", n)
	}
	got := lastMainText(main)
	if !strings.Contains(got, "PRE") || strings.Contains(got, "one") || !strings.Contains(got, "three") || !strings.HasSuffix(got, "four") {
		t.Fatalf("request after compaction = %q", got)
	}
	if evs := compactionEvents(t, bus); eventTypes(evs) != "compaction.started:auto,compaction.ended:auto" {
		t.Fatalf("events = %+v", evs)
	}
}

// A tail above 40% of the budget (340 of 850) discards the held summary.
func TestPrecomputeLongTailSummarisesAgain(t *testing.T) {
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), measuredReply(strings.Repeat("c", 2000), 900), say("done"))
	sum := fake.New(say("PRE"), say("FRESH"))
	r, _, _, _ := setup(t, splitProvider{main, sum}, precomputeOn)
	runWindow(t, r, "one", "two", "three", "four")
	if n := len(sum.Requests()); n != 2 {
		t.Fatalf("summary requests = %d, want background + fresh", n)
	}
	if got := lastMainText(main); !strings.Contains(got, "FRESH") || strings.Contains(got, "PRE") {
		t.Fatalf("request after compaction = %q", got)
	}
}

// With less than 30 s of the 5-minute cache life left nothing starts.
func TestPrecomputeNeedsCacheLife(t *testing.T) {
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), measuredReply("c", 900), say("done"))
	sum := fake.New(say("FRESH"))
	r, _, _, _ := setup(t, splitProvider{main, sum}, func(d *agent.Deps) {
		precomputeOn(d)
		d.Now = func() time.Time { return time.Now().Add(agent.CacheLife - agent.CacheMargin + time.Second) }
	})
	runWindow(t, r, "one", "two", "three")
	if n := len(sum.Requests()); n != 0 {
		t.Fatalf("background summary started with the cache about to expire: %d", n)
	}
	runWindow(t, r, "four")
	if got := lastMainText(main); len(sum.Requests()) != 1 || !strings.Contains(got, "FRESH") {
		t.Fatalf("summary requests = %d, request = %q", len(sum.Requests()), got)
	}
}

func TestPrecomputeOffByDefault(t *testing.T) {
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), say("c"))
	sum := fake.New(say("PRE"))
	r, _, _, _ := setup(t, splitProvider{main, sum}, keepNone)
	runWindow(t, r, "one", "two", "three")
	if n := len(sum.Requests()); n != 0 {
		t.Fatalf("summary requests = %d", n)
	}
}

// Two failed background summaries stop precompute until the next
// compaction; after it a new cycle starts one again.
func TestPrecomputeStopsAfterTwoFailures(t *testing.T) {
	bad := fake.Turn{Err: provider.NewError(fake.ID, "", 500, provider.KindServer, "boom")}
	main := fake.New(
		measuredReply("a", 10), measuredReply("b", 500), measuredReply("c", 550), measuredReply("d", 600),
		measuredReply("e", 650), measuredReply("f", 900), measuredReply("g", 300), measuredReply("h", 700), say("i"),
	)
	sum := fake.New(bad, bad, say("S"))
	r, _, _, _ := setup(t, splitProvider{main, sum}, precomputeOn)
	runWindow(t, r, "p1", "p2", "p3", "p4", "p5", "p6")
	if n := len(sum.Requests()); n != 2 {
		t.Fatalf("background summaries = %d, want 2 then none", n)
	}
	// p7 compacts (the held summary failed, so a fresh one is written);
	// p8 goes idle past the start point of the new cycle (300 → 575).
	runWindow(t, r, "p7")
	if n := len(sum.Requests()); n != 3 {
		t.Fatalf("summary requests after compaction = %d, want 3", n)
	}
	runWindow(t, r, "p8", "p9")
	if n := len(sum.Requests()); n != 4 {
		t.Fatalf("summary requests in the new cycle = %d, want 4", n)
	}
}

// StopPrecompute (session delete) and Shutdown cancel a running background
// summary and start no new one.
func TestPrecomputeStops(t *testing.T) {
	for name, stop := range map[string]func(*agent.Runner){
		"delete":   func(r *agent.Runner) { r.StopPrecompute() },
		"shutdown": func(r *agent.Runner) { _ = r.Shutdown(context.Background()) },
	} {
		t.Run(name, func(t *testing.T) {
			main := fake.New(measuredReply("a", 10), measuredReply("b", 500), measuredReply("c", 550), say("d"))
			sum := &stallingSummary{started: make(chan struct{})}
			r, _, _, _ := setup(t, splitProvider{main, sum}, precomputeOn)
			for _, text := range []string{"one", "two"} {
				in := ask(text)
				in.ContextLimit = 1000
				if _, err := r.Start(context.Background(), in); err != nil {
					t.Fatal(err)
				}
				waitIdle(t, r)
			}
			// The summary starts in a goroutine after the session is idle.
			select {
			case <-sum.started:
			case <-time.After(5 * time.Second):
				t.Fatal("background summary did not start")
			}
			if sum.calls.Load() != 1 {
				t.Fatalf("background summaries = %d", sum.calls.Load())
			}
			stop(r)
			deadline := time.Now().Add(5 * time.Second)
			for sum.cancelled.Load() != 1 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if sum.cancelled.Load() != 1 {
				t.Fatal("background summary was not cancelled")
			}
			if name == "delete" {
				runWindow(t, r, "four")
				if sum.calls.Load() != 1 {
					t.Fatalf("a background summary started after stop: %d", sum.calls.Load())
				}
			}
		})
	}
}

// A prompt that arrives while the background summary runs cancels it.
func TestPrecomputeCancelledByNewPrompt(t *testing.T) {
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), say("c"))
	sum := &stallingSummary{started: make(chan struct{})}
	r, _, _, _ := setup(t, splitProvider{main, sum}, precomputeOn)
	for _, text := range []string{"one", "two"} {
		in := ask(text)
		in.ContextLimit = 1000
		if _, err := r.Start(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, r)
	}
	select {
	case <-sum.started:
	case <-time.After(5 * time.Second):
		t.Fatal("background summary did not start at idle")
	}
	in := ask("three")
	in.ContextLimit = 1000
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	deadline := time.Now().Add(5 * time.Second)
	for sum.cancelled.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if sum.cancelled.Load() < 1 {
		t.Fatal("background summary was not cancelled by the new prompt")
	}
	if err := r.PrecomputeError(); err != nil {
		t.Fatalf("a cancelled summary is not a failure: %v", err)
	}
}

// A failed background summary is recorded and the session keeps working.
func TestPrecomputeFailureIsRecorded(t *testing.T) {
	bad := fake.Turn{Err: provider.NewError(fake.ID, "", 500, provider.KindServer, "boom")}
	main := fake.New(measuredReply("a", 10), measuredReply("b", 500), say("c"))
	sum := fake.New(bad)
	r, _, _, _ := setup(t, splitProvider{main, sum}, precomputeOn)
	runWindow(t, r, "one", "two")
	if r.PrecomputeError() == nil {
		t.Fatal("the failure of the background summary was not recorded")
	}
	runWindow(t, r, "three")
	if got := lastMainText(main); !strings.HasSuffix(got, "three") {
		t.Fatalf("session unusable after a failed summary: %q", got)
	}
}
