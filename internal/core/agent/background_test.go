package agent_test

import (
	"context"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// releaseProvider answers "child done" once release is closed.
type releaseProvider struct{ release chan struct{} }

func (releaseProvider) ID() string             { return "fake" }
func (releaseProvider) NeedsCredentials() bool { return false }
func (g releaseProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		select {
		case <-g.release:
		case <-ctx.Done():
			yield(nil, ctx.Err())
			return
		}
		if yield(provider.TextDelta{Text: "child done"}, nil) {
			yield(provider.Finish{Reason: provider.FinishStop}, nil)
		}
	}
}

type notices struct {
	mu   sync.Mutex
	got  []string
	seen chan struct{}
}

func (n *notices) notify(_ context.Context, parentID, text string, _ session.Notice) error {
	n.mu.Lock()
	n.got = append(n.got, parentID+": "+text)
	n.mu.Unlock()
	select {
	case n.seen <- struct{}{}:
	default:
	}
	return nil
}

func (n *notices) list() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.got...)
}

func TestBackgroundSubagentReturnsAtOnceAndNotifies(t *testing.T) {
	g := releaseProvider{release: make(chan struct{})}
	h, _, parentID := subagentHost(t, g)
	bus := event.New()
	h.Bus = bus
	n := &notices{seen: make(chan struct{}, 4)}
	h.Notify = n.notify

	start := time.Now()
	res, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go", Background: true})
	if err != nil || !res.Background || res.SessionID == "" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("background call waited for the child")
	}
	if bg := h.Background(parentID); len(bg) != 1 || bg[0].SessionID != res.SessionID || bg[0].Agent != "helper" {
		t.Fatalf("running = %+v", bg)
	}
	if len(n.list()) != 0 {
		t.Fatal("notified before the child finished")
	}
	close(g.release)
	select {
	case <-n.seen:
	case <-time.After(5 * time.Second):
		t.Fatal("no notice")
	}
	got := n.list()
	if len(got) != 1 || !strings.HasPrefix(got[0], parentID+": ") || !strings.Contains(got[0], "child done") ||
		!strings.Contains(got[0], res.SessionID) {
		t.Fatalf("notices = %q", got)
	}
	if len(h.Background(parentID)) != 0 {
		t.Fatal("child still listed")
	}
	var started, ended int
	for _, e := range bus.Snapshot() {
		switch e.Type {
		case event.TypeSubagentStarted:
			started++
		case event.TypeSubagentEnded:
			ended++
			if !strings.Contains(string(e.Data), `"outcome":"completed"`) {
				t.Fatalf("ended = %s", e.Data)
			}
		}
	}
	if started != 1 || ended != 1 {
		t.Fatalf("started %d ended %d", started, ended)
	}
}

func TestStopChildrenStopsWithoutNotice(t *testing.T) {
	b := blockingProvider{started: make(chan struct{})}
	h, st, parentID := subagentHost(t, b)
	n := &notices{seen: make(chan struct{}, 4)}
	h.Notify = n.notify
	res, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	<-b.started
	if k := h.StopChildren("other"); k != 0 {
		t.Fatalf("stopped another session's child: %d", k)
	}
	if k := h.StopChildren(parentID); k != 1 {
		t.Fatalf("stopped = %d", k)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(h.Background(parentID)) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.Background(parentID)) != 0 {
		t.Fatal("child still running")
	}
	time.Sleep(50 * time.Millisecond)
	if got := n.list(); len(got) != 0 {
		t.Fatalf("notice after stop: %q", got)
	}
	msgs, _ := st.Messages(context.Background(), res.SessionID)
	if last := msgs[len(msgs)-1].Message; last.Outcome != "aborted" {
		t.Fatalf("child outcome = %q", last.Outcome)
	}
}

func TestBackgroundObeysDepthLimit(t *testing.T) {
	h, st, parentID := subagentHost(t, releaseProvider{release: make(chan struct{})})
	child, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go", Background: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: child.SessionID, Agent: "helper", Prompt: "deeper", Background: true})
	if err == nil || !strings.Contains(err.Error(), "depth limit") {
		t.Fatalf("err = %v", err)
	}
	list, _ := st.ListSessions(context.Background(), "prj_1")
	if len(list) != 2 {
		t.Fatalf("sessions = %d", len(list))
	}
	h.StopChildren(parentID)
}

func TestBackgroundToolResult(t *testing.T) {
	g := releaseProvider{release: make(chan struct{})}
	h, _, parentID := subagentHost(t, g)
	res, err := tool.Invoke(context.Background(), tool.NewSubagent(h), tool.Call{ID: "c", SessionID: parentID,
		Input: []byte(`{"agent":"helper","prompt":"go","background":true}`)})
	if err != nil || res.IsError || !strings.Contains(res.Text, "in the background") || res.Metadata["background"] != true {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	close(g.release)
	_ = agent.Depth // keep the import for helpers
}
