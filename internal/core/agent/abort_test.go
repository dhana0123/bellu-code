package agent_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// shellExec adapts the real shell tool to the agent's ToolExecutor and
// signals once the command has started.
type shellExec struct {
	sh      *tool.Shell
	started chan struct{}
}

func (s shellExec) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: tool.ShellName}} }

func (s shellExec) Run(ctx context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	close(s.started)
	res, err := s.sh.Run(ctx, tool.Call{ID: c.ID, Input: c.Arguments})
	return agent.ToolOutput{Text: res.Text}, err
}

// stuckExec ignores cancellation entirely.
type stuckExec struct{ started chan struct{} }

func (stuckExec) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "stuck"}} }
func (s stuckExec) Run(context.Context, provider.ToolCall, func(map[string]any)) (agent.ToolOutput, error) {
	close(s.started)
	time.Sleep(30 * time.Second)
	return agent.ToolOutput{Text: "late"}, nil
}

func newAbortRunner(t *testing.T, p provider.Provider, tools agent.ToolExecutor) (*agent.Runner, *session.Store, *event.Bus, string) {
	t.Helper()
	_, st, bus, sid := setup(t, p)
	return agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: tools}), st, bus, sid
}

// abortSlack allows scheduling overhead on top of the 2 s grace for the
// tool that never returns.
const abortSlack = 2*time.Second + 300*time.Millisecond

func abortPrompt() agent.PromptInput {
	return agent.PromptInput{Text: "go", Agent: agent.Agent{Name: "build"}, Model: "fake/m"}
}

func requireAbortedWithin(t *testing.T, r *agent.Runner, st *session.Store, bus *event.Bus, sid string, started chan struct{}, limit time.Duration) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("tool never started")
	}
	begin := time.Now()
	if !r.Interrupt() {
		t.Fatal("interrupt found no running turn")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatalf("turn did not end: %v", err)
	}
	if d := time.Since(begin); d > limit {
		t.Fatalf("abort took %v, want <= %v", d, limit)
	}
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var last session.Message
	for _, m := range msgs {
		if m.Message.Role == session.RoleAssistant {
			last = m.Message
		}
	}
	if last.Outcome != session.OutcomeAborted {
		t.Fatalf("outcome = %q, want aborted", last.Outcome)
	}
	if n := count(bus, event.TypeSessionIdle); n != 1 {
		t.Fatalf("idle events = %d, want 1", n)
	}
}

func TestAbortStopsRunningShellWithinTwoSeconds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	paths, err := tool.NewPaths(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	exec := shellExec{sh: tool.NewShell(paths), started: make(chan struct{})}
	p := fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.TextDelta{Text: "running"},
			provider.ToolCall{ID: "c1", Name: tool.ShellName, Arguments: []byte(`{"command":"sleep 60"}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "never"}}},
	)
	r, st, bus, sid := newAbortRunner(t, p, exec)
	if _, err := r.Start(context.Background(), abortPrompt()); err != nil {
		t.Fatal(err)
	}
	requireAbortedWithin(t, r, st, bus, sid, exec.started, 2*time.Second)
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, want 1 (no request after abort)", n)
	}
}

func TestAbortDoesNotWaitForToolThatIgnoresCancellation(t *testing.T) {
	exec := stuckExec{started: make(chan struct{})}
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "stuck", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}})
	r, st, bus, sid := newAbortRunner(t, p, exec)
	if _, err := r.Start(context.Background(), abortPrompt()); err != nil {
		t.Fatal(err)
	}
	requireAbortedWithin(t, r, st, bus, sid, exec.started, abortSlack)
}

func TestAbortStopsBlockedProviderStreamWithinTwoSeconds(t *testing.T) {
	b := blockingProvider{started: make(chan struct{})}
	r, st, bus, sid := newAbortRunner(t, b, nil)
	if _, err := r.Start(context.Background(), abortPrompt()); err != nil {
		t.Fatal(err)
	}
	requireAbortedWithin(t, r, st, bus, sid, b.started, 2*time.Second)
}

func TestInterruptWithoutTurnChangesNothing(t *testing.T) {
	r, st, bus, sid := newAbortRunner(t, fake.New(), nil)
	if r.Interrupt() {
		t.Fatal("interrupt reported a running turn")
	}
	msgs, _ := st.Messages(context.Background(), sid)
	if len(msgs) != 0 || len(bus.Snapshot()) != 0 && count(bus, event.TypeSessionIdle) != 0 {
		t.Fatalf("interrupt changed state: %d messages", len(msgs))
	}
}
