package agent_test

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// gated holds each child's reply until its prompt's gate opens. A prompt
// starting with "fail-" ends with a non-retryable error.
type gated struct {
	mu    sync.Mutex
	gates map[string]chan struct{}
}

func (*gated) ID() string             { return "fake" }
func (*gated) NeedsCredentials() bool { return false }

func (g *gated) gate(prompt string) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gates == nil {
		g.gates = map[string]chan struct{}{}
	}
	c, ok := g.gates[prompt]
	if !ok {
		c = make(chan struct{})
		g.gates[prompt] = c
	}
	return c
}

func (g *gated) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	text := ""
	for _, m := range req.Messages {
		if m.Role == provider.RoleUser {
			text = m.Text
		}
	}
	prompt := text
	g.mu.Lock()
	for key := range g.gates {
		if strings.Contains(text, key) {
			prompt = key
		}
	}
	g.mu.Unlock()
	return func(yield func(provider.Part, error) bool) {
		select {
		case <-g.gate(prompt):
		case <-ctx.Done():
			yield(nil, ctx.Err())
			return
		}
		if strings.HasPrefix(prompt, "fail-") {
			yield(nil, provider.NewError("fake", "m", 400, provider.KindInvalidRequest, "model refused"))
			return
		}
		if yield(provider.TextDelta{Text: "done " + prompt}, nil) {
			yield(provider.Finish{Reason: provider.FinishStop}, nil)
		}
	}
}

type spawned struct{ id, prompt string }

// spawn starts k background children; it fails when any call waits for a child.
func spawn(t *rapid.T, g *gated, run func(string) (tool.SubagentResult, error), k int, fail []bool) []spawned {
	var out []spawned
	for i := 0; i < k; i++ {
		prompt := fmt.Sprintf("ok-job%d", i)
		if fail[i] {
			prompt = fmt.Sprintf("fail-job%d", i)
		}
		g.gate(prompt)
		done := make(chan struct{})
		var res tool.SubagentResult
		var err error
		go func() { res, err = run(prompt); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("background call blocked on its child")
		}
		if err != nil || !res.Background || res.SessionID == "" {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		out = append(out, spawned{res.SessionID, prompt})
	}
	return out
}

// Feature: bellu-codemode-worktree-background, Property 6: Background subagent calls never block the parent call
// Feature: bellu-codemode-worktree-background, Property 7: Every background child reaching a terminal outcome delivers exactly one completion notice
//
// **Validates: Requirements 6.1, 6.3, 7.1, 7.2**
func TestProperty6And7BackgroundNoticeOnce(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(1, 4).Draw(t, "children")
		fail := rapid.SliceOfN(rapid.Bool(), k, k).Draw(t, "fail")
		g := &gated{}
		h, _, parentID := subagentHost(tt, g)
		n := &notices{seen: make(chan struct{}, 16)}
		h.Notify = n.notify
		kids := spawn(t, g, func(p string) (tool.SubagentResult, error) {
			return h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: p, Background: true})
		}, k, fail)
		if len(n.list()) != 0 {
			t.Fatal("notice before any child finished")
		}
		for _, i := range rapid.Permutation(kids).Draw(t, "order") {
			close(g.gate(i.prompt))
		}
		deadline := time.Now().Add(10 * time.Second)
		for len(n.list()) < k && time.Now().Before(deadline) {
			select {
			case <-n.seen:
			case <-time.After(50 * time.Millisecond):
			}
		}
		time.Sleep(20 * time.Millisecond)
		got := n.list()
		if len(got) != k {
			t.Fatalf("notices = %d, want %d: %q", len(got), k, got)
		}
		for _, c := range kids {
			count := 0
			for _, line := range got {
				if strings.Contains(line, c.id) {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("child %s has %d notices", c.id, count)
			}
		}
		if len(h.Background(parentID)) != 0 {
			t.Fatal("children still listed")
		}
	})
}

// Feature: bellu-codemode-worktree-background, Property 8: Aborting or deleting the parent stops every one of its background children
//
// **Validates: Requirements 8.1, 8.2**
func TestProperty8StopParentStopsChildren(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(1, 4).Draw(t, "children")
		g := &gated{}
		h, st, parentID := subagentHost(tt, g)
		n := &notices{seen: make(chan struct{}, 16)}
		h.Notify = n.notify
		kids := spawn(t, g, func(p string) (tool.SubagentResult, error) {
			return h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: p, Background: true})
		}, k, make([]bool, k))
		if got := h.StopChildren(parentID); got != k {
			t.Fatalf("stopped %d, want %d", got, k)
		}
		deadline := time.Now().Add(10 * time.Second)
		for len(h.Background(parentID)) > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(h.Background(parentID)) != 0 {
			t.Fatal("children still running")
		}
		for _, c := range kids {
			close(g.gate(c.prompt))
			msgs, _ := st.Messages(context.Background(), c.id)
			if last := msgs[len(msgs)-1].Message; last.Outcome != "aborted" {
				t.Fatalf("child outcome = %q", last.Outcome)
			}
		}
		time.Sleep(20 * time.Millisecond)
		if got := n.list(); len(got) != 0 {
			t.Fatalf("notices after stop: %q", got)
		}
	})
}

// Feature: bellu-agent-parity, Property 12: Depth limit
//
// **Validates: Requirements 7.1**
func TestParityProperty12DepthLimit(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.IntRange(0, 4).Draw(t, "ancestors")
		var depth *int
		d := 1
		if rapid.Bool().Draw(t, "configured") {
			d = rapid.IntRange(0, 5).Draw(t, "subagent_depth")
			depth = &d
		}
		h, st, rootID := subagentHost(tt, fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}}))
		h.Config = func() config.Config {
			return config.Config{Runtime: &config.Runtime{SubagentDepth: depth},
				Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent}}}
		}
		ctx := context.Background()
		caller := rootID
		for i := 0; i < k; i++ {
			s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1", ParentID: caller})
			if err != nil {
				t.Fatal(err)
			}
			caller = s.ID
		}
		_, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: caller, Agent: "helper", Prompt: "go"})
		kids := children(tt, st, caller)
		if k < d {
			if err != nil || len(kids) != 1 {
				t.Fatalf("k=%d d=%d: err %v children %d", k, d, err, len(kids))
			}
		} else if err == nil || len(kids) != 0 {
			t.Fatalf("k=%d d=%d: started a child (err %v, children %d)", k, d, err, len(kids))
		}
	})
}

// Feature: bellu-agent-parity, Property 13: Follow-up reuses the child and links it
//
// **Validates: Requirements 7.3, 7.4, 7.5**
func TestParityProperty13FollowUpReusesChild(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "followUps")
		var script []fake.Turn
		for i := 0; i <= n; i++ {
			script = append(script, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: fmt.Sprintf("reply%d", i)}}})
		}
		h, st, parentID := subagentHost(tt, fake.New(script...))
		ctx := context.Background()
		var linked []string
		progress := func(m map[string]any) {
			if id, ok := m["session_id"].(string); ok {
				linked = append(linked, id)
			}
		}
		first, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "p0", Progress: progress})
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= n; i++ {
			if rapid.Bool().Draw(t, "foreignFirst") {
				bad := rapid.SampledFrom([]string{parentID, "ses_missing", ""}).Draw(t, "foreign")
				if bad != "" {
					if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "x", SessionID: bad}); err == nil {
						t.Fatalf("follow-up into %q accepted", bad)
					}
				}
			}
			res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper",
				Prompt: fmt.Sprintf("p%d", i), SessionID: first.SessionID, Progress: progress})
			if err != nil || res.SessionID != first.SessionID || res.Text != fmt.Sprintf("reply%d", i) {
				t.Fatalf("follow-up %d: %+v %v", i, res, err)
			}
		}
		if kids := children(tt, st, parentID); len(kids) != 1 {
			t.Fatalf("children = %d, want 1", len(kids))
		}
		if u := childPrompts(tt, st, first.SessionID); len(u) != n+1 {
			t.Fatalf("child prompts = %q", u)
		}
		if len(linked) < n+1 {
			t.Fatalf("progress linked %d calls, want %d", len(linked), n+1)
		}
		for _, id := range linked {
			if id != first.SessionID {
				t.Fatalf("linked %q, want %q", id, first.SessionID)
			}
		}
	})
}
