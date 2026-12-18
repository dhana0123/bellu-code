package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// gatedProvider streams the tool calls of its first request, then waits for
// release before it sends Finish. Later requests answer with text.
type gatedProvider struct {
	calls   []provider.ToolCall
	release chan struct{}
	mu      sync.Mutex
	n       int
}

func (*gatedProvider) ID() string             { return "fake" }
func (*gatedProvider) NeedsCredentials() bool { return false }
func (p *gatedProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	p.mu.Lock()
	p.n++
	first := p.n == 1
	p.mu.Unlock()
	return func(yield func(provider.Part, error) bool) {
		if !first {
			if yield(provider.TextDelta{Text: "done"}, nil) {
				yield(provider.Finish{Reason: provider.FinishStop}, nil)
			}
			return
		}
		for _, c := range p.calls {
			if !yield(c, nil) {
				return
			}
		}
		select {
		case <-p.release:
		case <-ctx.Done():
			yield(nil, ctx.Err())
			return
		}
		yield(provider.Finish{Reason: provider.FinishToolCalls}, nil)
	}
}

// barrierTools blocks every call until want calls have started, so the
// turn only finishes when they all run at the same time.
type barrierTools struct {
	want    int
	mu      sync.Mutex
	started int
	all     chan struct{}
	first   chan struct{}
	once    sync.Once
	meta    bool
}

func newBarrierTools(want int) *barrierTools {
	return &barrierTools{want: want, all: make(chan struct{}), first: make(chan struct{})}
}

func (*barrierTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "work"}} }
func (b *barrierTools) Run(ctx context.Context, c provider.ToolCall, progress func(map[string]any)) (agent.ToolOutput, error) {
	b.once.Do(func() { close(b.first) })
	b.mu.Lock()
	b.started++
	if b.started == b.want {
		close(b.all)
	}
	b.mu.Unlock()
	if b.meta && progress != nil {
		progress(map[string]any{"child": "ses_" + c.ID})
	}
	select {
	case <-b.all:
	case <-ctx.Done():
		return agent.ToolOutput{}, ctx.Err()
	}
	out := agent.ToolOutput{Text: "ok:" + c.ID}
	if b.meta {
		out.Metadata = map[string]any{"done": true}
	}
	return out, nil
}

func workCalls(n int) []provider.ToolCall {
	out := make([]provider.ToolCall, n)
	for i := range out {
		out[i] = provider.ToolCall{ID: fmt.Sprintf("c%d", i), Name: "work", Arguments: []byte(`{}`)}
	}
	return out
}

type toolPart struct {
	CallID   string
	Status   string         `json:"status"`
	Output   string         `json:"output"`
	Error    string         `json:"error"`
	Metadata map[string]any `json:"metadata"`
}

func toolParts(t *testing.T, st *session.Store, sid string) []toolPart {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var out []toolPart
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type != session.PartTool {
				continue
			}
			var d toolPart
			if err := json.Unmarshal(p.Data, &d); err != nil {
				t.Fatal(err)
			}
			d.CallID = p.CallID
			out = append(out, d)
		}
	}
	return out
}

func runTurn(t *testing.T, p provider.Provider, tools agent.ToolExecutor) (*agent.Runner, *session.Store, string) {
	t.Helper()
	_, st, bus, sid := setup(t, p)
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: tools})
	if _, err := r.Start(context.Background(), agent.PromptInput{Text: "go", Agent: agent.Agent{Name: "build"}, Model: "fake/m"}); err != nil {
		t.Fatal(err)
	}
	return r, st, sid
}

func TestToolStartsWhileStreamIsOpen(t *testing.T) {
	p := &gatedProvider{calls: workCalls(1), release: make(chan struct{})}
	tools := newBarrierTools(1)
	r, st, sid := runTurn(t, p, tools)
	select {
	case <-tools.first:
	case <-time.After(5 * time.Second):
		t.Fatal("the tool did not start before the stream finished")
	}
	close(p.release)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	parts := toolParts(t, st, sid)
	if len(parts) != 1 || parts[0].Status != "completed" || parts[0].Output != "ok:c0" {
		t.Fatalf("parts = %+v", parts)
	}
}

func TestManyCallsRunAtOnceInArrivalOrder(t *testing.T) {
	const n = 12 // above any small cap: the barrier needs all of them at once
	p := &gatedProvider{calls: workCalls(n), release: make(chan struct{})}
	close(p.release)
	tools := newBarrierTools(n)
	tools.meta = true
	r, st, sid := runTurn(t, p, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatalf("calls did not all run at once: %v", err)
	}
	parts := toolParts(t, st, sid)
	if len(parts) != n {
		t.Fatalf("parts = %d, want %d", len(parts), n)
	}
	for i, tp := range parts {
		if tp.CallID != fmt.Sprintf("c%d", i) {
			t.Fatalf("part %d is call %s: parts must follow arrival order", i, tp.CallID)
		}
		if tp.Status != "completed" || tp.Output != "ok:"+tp.CallID {
			t.Fatalf("part %d = %+v", i, tp)
		}
		if tp.Metadata["child"] != "ses_"+tp.CallID || tp.Metadata["done"] != true {
			t.Fatalf("part %d metadata = %v", i, tp.Metadata)
		}
	}
}

func TestAbortSettlesEveryStartedCallOnce(t *testing.T) {
	p := &gatedProvider{calls: workCalls(3), release: make(chan struct{})}
	tools := newBarrierTools(100) // never reached: calls wait until aborted
	r, st, sid := runTurn(t, p, tools)
	select {
	case <-tools.first:
	case <-time.After(5 * time.Second):
		t.Fatal("no call started")
	}
	begin := time.Now()
	if !r.Abort() {
		t.Fatal("no turn to abort")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begin); d > agent.AbortGrace+time.Second {
		t.Fatalf("abort took %v", d)
	}
	for _, tp := range toolParts(t, st, sid) {
		if tp.Status != "error" || tp.Error == "" {
			t.Fatalf("call %s not settled as an error: %+v", tp.CallID, tp)
		}
	}
}
