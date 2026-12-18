package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// scriptProvider streams parts on the first request and "done" after.
type scriptProvider struct {
	parts []provider.Part
	mu    sync.Mutex
	reqs  []provider.Request
}

func (*scriptProvider) ID() string             { return "fake" }
func (*scriptProvider) NeedsCredentials() bool { return false }
func (p *scriptProvider) Stream(_ context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	first := len(p.reqs) == 1
	p.mu.Unlock()
	return func(yield func(provider.Part, error) bool) {
		if !first {
			if yield(provider.TextDelta{Text: "done"}, nil) {
				yield(provider.Finish{Reason: provider.FinishStop}, nil)
			}
			return
		}
		for _, part := range p.parts {
			if !yield(part, nil) {
				return
			}
		}
		yield(provider.Finish{Reason: provider.FinishToolCalls}, nil)
	}
}

func (p *scriptProvider) requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.reqs...)
}

// sleepyTools sleeps the drawn duration of each call.
type sleepyTools struct {
	delay map[string]time.Duration
	runs  atomic.Int32
}

func (*sleepyTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "work"}} }
func (s *sleepyTools) Run(ctx context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	s.runs.Add(1)
	select {
	case <-time.After(s.delay[c.ID]):
	case <-ctx.Done():
		return agent.ToolOutput{}, ctx.Err()
	}
	return agent.ToolOutput{Text: "ok:" + c.ID}, nil
}

// Feature: bellu-agent-parity, Property 3: Tool parts follow call arrival order
// Feature: bellu-agent-parity, Property 4: Every started call settles once
//
// **Validates: Requirements 3.1, 3.2, 3.3, 3.4**
func TestParityProperty3And4ToolPartsOrderedAndSettled(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(t, "calls")
		tools := &sleepyTools{delay: map[string]time.Duration{}}
		var parts []provider.Part
		var order []string
		for i := 0; i < n; i++ {
			if rapid.Bool().Draw(t, "textBefore") {
				parts = append(parts, provider.TextDelta{Text: "t"})
			}
			id := fmt.Sprintf("c%d", i)
			order = append(order, id)
			tools.delay[id] = time.Duration(rapid.IntRange(0, 15).Draw(t, "ms")) * time.Millisecond
			parts = append(parts, provider.ToolCall{ID: id, Name: "work", Arguments: []byte(`{}`)})
		}
		p := &scriptProvider{parts: parts}
		r, st, sid := runTurn(tt, p, tools)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Wait(ctx); err != nil {
			t.Fatal(err)
		}
		got := toolParts(tt, st, sid)
		if len(got) != n || int(tools.runs.Load()) != n {
			t.Fatalf("parts %d runs %d, want %d", len(got), tools.runs.Load(), n)
		}
		for i, tp := range got {
			if tp.CallID != order[i] {
				t.Fatalf("part %d is %s, want %s", i, tp.CallID, order[i])
			}
			if tp.Status != "completed" || tp.Output != "ok:"+tp.CallID {
				t.Fatalf("part %d not settled: %+v", i, tp)
			}
		}
		// The next request carries one result per call.
		reqs := p.requests()
		if len(reqs) != 2 {
			t.Fatalf("requests = %d", len(reqs))
		}
		raw, _ := json.Marshal(reqs[1].Messages)
		for _, id := range order {
			if c := strings.Count(string(raw), "ok:"+id+`"`); c != 1 {
				t.Fatalf("result of %s sent %d times", id, c)
			}
		}
		// Nothing changes once the turn is over.
		time.Sleep(20 * time.Millisecond)
		again := toolParts(tt, st, sid)
		for i := range again {
			if again[i].Status != got[i].Status || again[i].Output != got[i].Output {
				t.Fatalf("part %d changed after the turn", i)
			}
		}
	})
}

// Feature: bellu-agent-parity, Property 5: Tools overlap with streaming without a cap
//
// **Validates: Requirements 3.1, 3.5**
func TestParityProperty5ToolsOverlapWithoutCap(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(1, 24).Draw(t, "calls")
		p := &gatedProvider{calls: workCalls(k), release: make(chan struct{})}
		tools := newBarrierTools(k)
		r, st, sid := runTurn(tt, p, tools)
		// The first call starts while the stream is still open.
		select {
		case <-tools.first:
		case <-time.After(5 * time.Second):
			t.Fatal("no call started before the stream ended")
		}
		// All k calls are running at the same time before the stream ends.
		select {
		case <-tools.all:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d calls ran at once", tools.started, k)
		}
		close(p.release)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Wait(ctx); err != nil {
			t.Fatal(err)
		}
		if got := toolParts(tt, st, sid); len(got) != k {
			t.Fatalf("parts = %d", len(got))
		}
	})
}

// rejectRig runs one step with calls c0..c(n-1); c0 asks, the others are free.
func rejectRig(t *testing.T, n int) (*agent.Runner, *permission.Manager, *session.Store, *event.Bus, string, *scriptProvider, *atomic.Int32, permission.Request) {
	t.Helper()
	parts := []provider.Part{provider.ToolCall{ID: "c0", Name: "asked", Arguments: []byte(`{}`)}}
	for i := 1; i < n; i++ {
		parts = append(parts, provider.ToolCall{ID: fmt.Sprintf("c%d", i), Name: "free", Arguments: []byte(`{}`)})
	}
	p := &scriptProvider{parts: parts}
	_, st, bus, sid := setup(t, p)
	pm := permission.New(bus, config.Permissions{"asked": {Action: config.ActionAsk}, "*": {Action: config.ActionAllow}})
	runs, free := &atomic.Int32{}, &atomic.Int32{}
	box := agent.NewToolbox(pm, stubTool{"asked", runs}, stubTool{"free", free})
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: box})
	if _, err := r.Submit(context.Background(), ask("hi"), ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List(sid)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(2 * time.Millisecond)
	}
	return r, pm, st, bus, sid, p, free, pm.List(sid)[0]
}

// Feature: bellu-agent-parity, Property 6: A plain rejection ends the turn as aborted
//
// **Validates: Requirements 5.4, 17.4**
func TestParityProperty6PlainRejectionAborts(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 6).Draw(rt, "calls")
		queued := rapid.IntRange(0, 3).Draw(rt, "queued")
		r, pm, st, bus, sid, p, free, req := rejectRig(t, n)
		for i := 0; i < queued; i++ {
			if _, err := r.Submit(context.Background(), ask(fmt.Sprintf("later%d", i)), session.DeliveryQueue); err != nil {
				rt.Fatal(err)
			}
		}
		if err := pm.Reply(req.ID, permission.ReplyReject); err != nil {
			rt.Fatal(err)
		}
		waitIdle(t, r)
		if len(p.requests()) != 1 {
			rt.Fatalf("requests = %d, want 1", len(p.requests()))
		}
		if int(free.Load()) != n-1 {
			rt.Fatalf("free calls ran %d, want %d", free.Load(), n-1)
		}
		for _, tp := range toolParts(t, st, sid) {
			if tp.Status != "completed" && tp.Status != "error" {
				rt.Fatalf("call %s left %q", tp.CallID, tp.Status)
			}
		}
		if o := idleOutcome(bus); o != session.OutcomeAborted {
			rt.Fatalf("turn outcome = %q", o)
		}
		if items, _ := st.PendingInbox(context.Background(), sid); len(items) != queued {
			rt.Fatalf("pending = %d, want %d", len(items), queued)
		}
	})
}

// Feature: bellu-agent-parity, Property 7: Feedback continues the loop
//
// **Validates: Requirements 5.3**
func TestParityProperty7FeedbackContinues(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(rt, "calls")
		feedback := rapid.StringMatching(`[a-z][a-z ]{0,30}[a-z]`).Draw(rt, "feedback")
		r, pm, st, bus, sid, p, _, req := rejectRig(t, n)
		if err := pm.ReplyWith(req.ID, permission.ReplyInput{Value: permission.ReplyReject, Feedback: feedback}); err != nil {
			rt.Fatal(err)
		}
		waitIdle(t, r)
		parts := toolParts(t, st, sid)
		if parts[0].CallID != "c0" || !strings.Contains(parts[0].Error, feedback) {
			rt.Fatalf("c0 = %+v", parts[0])
		}
		reqs := p.requests()
		if len(reqs) != 2 {
			rt.Fatalf("requests = %d, want 2", len(reqs))
		}
		raw, _ := json.Marshal(reqs[1].Messages)
		if !strings.Contains(string(raw), feedback) {
			rt.Fatalf("next request lacks the feedback: %s", raw)
		}
		if o := idleOutcome(bus); o != session.OutcomeCompleted {
			rt.Fatalf("turn outcome = %q", o)
		}
	})
}

// idleOutcome is the outcome of the last session.idle event.
func idleOutcome(bus *event.Bus) string {
	out := ""
	for _, e := range bus.Snapshot() {
		if e.Type == event.TypeSessionIdle {
			var d struct {
				Outcome string `json:"outcome"`
			}
			_ = json.Unmarshal(e.Data, &d)
			out = d.Outcome
		}
	}
	return out
}
