package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// echoTool returns its input as the result text.
type echoTool struct{ runs *atomic.Int32 }

func (echoTool) Name() string                    { return "echo" }
func (echoTool) Description() string             { return "echo" }
func (echoTool) InputSchema() *jsonschema.Schema { return &jsonschema.Schema{Type: "object"} }
func (echoTool) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{}, nil
}
func (e echoTool) Run(_ context.Context, c tool.Call) (tool.Result, error) {
	e.runs.Add(1)
	return tool.Result{Text: string(c.Input), Metadata: map[string]any{"n": 1}}, nil
}

func hookBox(h *hook.Runner) (*agent.Toolbox, *atomic.Int32) {
	runs := &atomic.Int32{}
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, echoTool{runs})
	box.Hooks = h
	return box, runs
}

func TestToolBeforeErrorRejectsCall(t *testing.T) {
	h := &hook.Runner{}
	h.Register(hook.ToolBefore, func(_ context.Context, ev *hook.Event) error {
		if ev.Tool != "echo" || ev.CallID != "c1" || ev.SessionID != "ses_1" || ev.Agent != "build" {
			t.Errorf("event %+v", ev)
		}
		return errors.New("echo is blocked here")
	})
	box, runs := hookBox(h)
	ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "ses_1", Agent: "build"})
	_, err := box.Run(ctx, provider.ToolCall{ID: "c1", Name: "echo", Arguments: []byte(`{}`)}, nil)
	if err == nil || err.Error() != "echo is blocked here" {
		t.Fatalf("err %v", err)
	}
	if runs.Load() != 0 {
		t.Fatal("tool ran")
	}
}

func TestToolHooksChangeInputAndOutput(t *testing.T) {
	h := &hook.Runner{Logger: func(string, ...any) {}}
	h.Register(hook.ToolBefore, func(_ context.Context, ev *hook.Event) error {
		ev.Input = json.RawMessage(`{"x":1}`)
		return nil
	})
	h.Register(hook.ToolAfter, func(_ context.Context, ev *hook.Event) error {
		*ev.Output += "!"
		ev.Metadata["seen"] = true
		return errors.New("logged only")
	})
	box, runs := hookBox(h)
	out, err := box.Run(context.Background(), provider.ToolCall{ID: "c1", Name: "echo", Arguments: []byte(`{}`)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 1 || out.Text != `{"x":1}!` || out.Metadata["seen"] != true {
		t.Fatalf("out %+v", out)
	}
}

func hookRunner(t *testing.T, p provider.Provider, h *hook.Runner, clk agent.Clock) (*agent.Runner, *session.Store, *event.Bus, string) {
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
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: s.ID, Provider: p, Clock: clk, Random: midJitter, Hooks: h})
	return r, st, bus, s.ID
}

func TestPromptHookRewritesText(t *testing.T) {
	h := &hook.Runner{}
	h.Register(hook.Prompt, func(_ context.Context, ev *hook.Event) error {
		ev.Prompt.Text = "rewritten: " + ev.Prompt.Text
		return nil
	})
	r, st, _, sid := hookRunner(t, fake.New(say("ok")), h, nil)
	if _, err := r.Start(context.Background(), ask("hi")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	texts, _ := storedUsers(t, st, sid)
	if len(texts) != 1 || texts[0] != "rewritten: hi" {
		t.Fatalf("users %q", texts)
	}
}

func TestRetryHookChangesDelayAndCancels(t *testing.T) {
	h := &hook.Runner{}
	h.Register(hook.Retry, func(_ context.Context, ev *hook.Event) error {
		if ev.Retry.Attempt >= 2 {
			ev.Retry.Cancel = true
		}
		ev.Retry.Delay = time.Millisecond * 7
		return nil
	})
	clk := &fakeClock{}
	p := fake.New(rateLimited(), rateLimited(), fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	r, _, bus, _ := hookRunner(t, p, h, clk)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if len(clk.slept) != 1 || clk.slept[0] != 7*time.Millisecond {
		t.Fatalf("delays %v", clk.slept)
	}
	if count(bus, event.TypeSessionError) != 1 || count(bus, event.TypeSessionRetry) != 1 {
		t.Fatal("want one retry, then a failed turn")
	}
}

func TestIdleHookAddsInboxItem(t *testing.T) {
	h := &hook.Runner{}
	fired := 0
	h.Register(hook.SessionIdle, func(_ context.Context, ev *hook.Event) error {
		fired++
		if fired == 1 && ev.Idle.Outcome == session.OutcomeCompleted {
			ev.Idle.Add = append(ev.Idle.Add, hook.IdlePrompt{Text: "follow up"})
		}
		return nil
	})
	r, st, bus, sid := hookRunner(t, fake.New(say("one"), say("two")), h, nil)
	if _, err := r.Start(context.Background(), ask("hi")); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	texts, turns := storedUsers(t, st, sid)
	if len(texts) != 2 || texts[1] != "follow up" || turns[0] == turns[1] {
		t.Fatalf("users %q turns %q", texts, turns)
	}
	if fired != 2 || count(bus, event.TypeSessionIdle) != 1 {
		t.Fatalf("fired %d, idle events %d", fired, count(bus, event.TypeSessionIdle))
	}
}
