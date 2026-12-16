package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// askRig starts a turn with two calls (an "asked" tool, then a "free" tool)
// and returns once the first call waits for a permission reply.
func askRig(t *testing.T) (*agent.Runner, *permission.Manager, *session.Store, string, *fake.Provider, *atomic.Int32, permission.Request) {
	t.Helper()
	runs := &atomic.Int32{}
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "asked", Arguments: []byte(`{}`)},
		provider.ToolCall{ID: "c2", Name: "free", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}})
	_, st, bus, sid := setup(t, p)
	pm := permission.New(bus, config.Permissions{
		"asked": {Action: config.ActionAsk},
		"*":     {Action: config.ActionAllow},
	})
	box := agent.NewToolbox(pm, stubTool{"asked", runs}, stubTool{"free", runs})
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: box})
	if _, err := r.Start(context.Background(), agent.PromptInput{Text: "hi", Agent: agent.Agent{Name: "build"}, Model: "fake/m"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List(sid)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return r, pm, st, sid, p, runs, pm.List(sid)[0]
}

func toolResults(t *testing.T, st *session.Store, sid string) map[string]string {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range msgs[1].Parts {
		if m.Type != session.PartTool {
			continue
		}
		var d struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		_ = json.Unmarshal(m.Data, &d)
		got[m.CallID] = d.Status + ":" + d.Error
	}
	return got
}

func TestRejectRecordsResultAndSkipsRemainingCalls(t *testing.T) {
	r, pm, st, sid, p, runs, req := askRig(t)
	if err := pm.Reply(req.ID, permission.ReplyReject); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 0 {
		t.Fatalf("tools ran %d times", runs.Load())
	}
	got := toolResults(t, st, sid)
	if got["c1"] != "error:rejected by user" {
		t.Fatalf("c1 = %q", got["c1"])
	}
	if _, ok := got["c2"]; !ok {
		t.Fatalf("c2 has no result: %v", got)
	}
	if got["c2"] == "completed:" || got["c2"] == "completed:ran free" {
		t.Fatalf("c2 ran: %q", got["c2"])
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, the turn should end after the rejection", n)
	}
}

func TestAbortWhilePendingRejectsAndEndsTurn(t *testing.T) {
	r, pm, st, sid, p, runs, req := askRig(t)
	if !r.Abort() {
		t.Fatal("Abort reported no running turn")
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 0 {
		t.Fatalf("tools ran %d times", runs.Load())
	}
	if left := pm.List(sid); len(left) != 0 {
		t.Fatalf("pending after abort: %v", left)
	}
	if err := pm.Reply(req.ID, permission.ReplyAllowOnce); !errors.Is(err, permission.ErrNotFound) {
		t.Fatalf("late reply err = %v, want ErrNotFound", err)
	}
	if got := toolResults(t, st, sid); got["c1"] != "error:rejected by user" {
		t.Fatalf("c1 = %q", got["c1"])
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, the turn should end after the abort", n)
	}
}

func TestBadRepliesLeavePendingCallAndMemoryUnchanged(t *testing.T) {
	r, pm, _, sid, _, runs, req := askRig(t)

	for _, bad := range []string{"", "allow", "ALLOW-ONCE", "reject "} {
		if err := pm.Reply(req.ID, bad); !errors.Is(err, permission.ErrBadValue) {
			t.Fatalf("Reply(%q) err = %v, want ErrBadValue", bad, err)
		}
	}
	if err := pm.Reply("per_unknown", permission.ReplyAllowAlways); !errors.Is(err, permission.ErrNotFound) {
		t.Fatalf("unknown id err = %v, want ErrNotFound", err)
	}
	// An unknown id with a bad value is still an error and changes nothing.
	if err := pm.Reply("per_unknown", "nope"); err == nil {
		t.Fatal("expected an error")
	}
	if got := pm.List(sid); len(got) != 1 || got[0].ID != req.ID {
		t.Fatalf("pending changed: %v", got)
	}
	if got := pm.Remembered("prj_1", "asked"); len(got) != 0 {
		t.Fatalf("remembered changed: %v", got)
	}
	if runs.Load() != 0 {
		t.Fatal("a tool ran before a valid reply")
	}

	// The call is still answerable with a valid reply, exactly once.
	if err := pm.Reply(req.ID, permission.ReplyAllowOnce); err != nil {
		t.Fatal(err)
	}
	if err := pm.Reply(req.ID, permission.ReplyAllowOnce); !errors.Is(err, permission.ErrNotFound) {
		t.Fatalf("second reply err = %v, want ErrNotFound", err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 2 {
		t.Fatalf("runs = %d, want both calls to run", runs.Load())
	}
}

func TestToolboxRunReturnsErrRejectedWhenContextEndsWhilePending(t *testing.T) {
	runs := &atomic.Int32{}
	pm := permission.New(nil, config.Permissions{"asked": {Action: config.ActionAsk}})
	box := agent.NewToolbox(pm, stubTool{"asked", runs})
	ctx, cancel := context.WithCancel(agent.WithCallScope(context.Background(), agent.CallScope{SessionID: "s", ProjectID: "p"}))
	done := make(chan error, 1)
	go func() {
		_, err := box.Run(ctx, provider.ToolCall{ID: "c", Name: "asked", Arguments: []byte(`{}`)})
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List("s")) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, agent.ErrRejected) {
		t.Fatalf("err = %v, want ErrRejected", err)
	}
	if runs.Load() != 0 {
		t.Fatal("tool ran")
	}
}
