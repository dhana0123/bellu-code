package agent_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// questionRig starts a build-agent turn whose step calls the question tool
// (c1) and a free tool (c2), and returns once the question is pending. The
// permission manager has no global rules, so the question runs only because
// the build agent allows it.
func questionRig(t *testing.T) (*agent.Runner, *question.Manager, *session.Store, string, *fake.Provider, question.Request, *atomic.Int32) {
	t.Helper()
	free := &atomic.Int32{}
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "question", Arguments: []byte(`{"questions":[{"header":"Lang","text":"Which language?","options":[{"label":"Go"},{"label":"Rust"}]}]}`)},
		provider.ToolCall{ID: "c2", Name: "free", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}})
	_, st, bus, sid := setup(t, p)
	qm := question.New(bus)
	pm := permission.New(bus, config.Permissions{"free": {Action: config.ActionAllow}})
	box := agent.NewToolbox(pm, tool.NewQuestion(qm), stubTool{"free", free})
	build, err := agent.Resolve(config.Config{}, agent.Build)
	if err != nil {
		t.Fatal(err)
	}
	r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: box})
	if _, err := r.Start(context.Background(), agent.PromptInput{Text: "hi", Agent: build, Model: "fake/m"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(qm.List(sid)) == 0 {
		if len(pm.List(sid)) > 0 {
			t.Fatal("the question asked for permission first")
		}
		if time.Now().After(deadline) {
			t.Fatal("no pending question")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return r, qm, st, sid, p, qm.List(sid)[0], free
}

func TestQuestionAnswerContinuesTheLoop(t *testing.T) {
	r, qm, st, sid, p, req, free := questionRig(t)
	if req.CallID != "c1" {
		t.Fatalf("call id = %q", req.CallID)
	}
	if err := qm.Answer(req.ID, question.Reply{Answers: [][]string{{"Zig"}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := toolResults(t, st, sid); got["c1"] != "completed:" || got["c2"] != "completed:" {
		t.Fatalf("results = %v", got)
	}
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	found := false
	for _, m := range reqs[1].Messages {
		if m.Role == provider.RoleToolResult && m.ToolCallID == "c1" && !m.IsError &&
			m.Text == tool.FormatAnswers([]question.Item{{Text: "Which language?"}}, [][]string{{"Zig"}}) {
			found = true
		}
	}
	if !found || free.Load() != 1 {
		t.Fatalf("answer missing from the next request (free ran %d): %+v", free.Load(), reqs[1].Messages)
	}
}

func TestQuestionDismissEndsTurnLikeReject(t *testing.T) {
	r, qm, st, sid, p, req, free := questionRig(t)
	if err := qm.Dismiss(req.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := toolResults(t, st, sid)
	if got["c1"] != "error:The user declined this tool call" || got["c2"] != "completed:" || free.Load() != 1 {
		t.Fatalf("results = %v (free ran %d)", got, free.Load())
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, the turn should end after the dismissal", n)
	}
}

func TestQuestionDismissWithMessageContinues(t *testing.T) {
	r, qm, st, sid, p, req, _ := questionRig(t)
	if err := qm.Dismiss(req.ID, "use Go, stop asking"); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := toolResults(t, st, sid); got["c1"] != "error:use Go, stop asking" {
		t.Fatalf("c1 = %q", got["c1"])
	}
	if n := len(p.Requests()); n != 2 {
		t.Fatalf("requests = %d, the loop should continue", n)
	}
}

func TestAbortWhileAskingEndsTurn(t *testing.T) {
	r, qm, st, sid, p, req, _ := questionRig(t)
	if !r.Abort() {
		t.Fatal("Abort reported no running turn")
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(qm.List("")) != 0 {
		t.Fatal("question left pending after abort")
	}
	if err := qm.Answer(req.ID, question.Reply{Answers: [][]string{{"Go"}}}); err == nil {
		t.Fatal("late answer accepted")
	}
	if got := toolResults(t, st, sid); got["c1"] != "error:The user declined this tool call" {
		t.Fatalf("c1 = %q", got["c1"])
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, the turn should end after the abort", n)
	}
}

func TestBuildAndPlanAllowQuestion(t *testing.T) {
	for _, name := range []string{agent.Build, agent.Plan} {
		a, err := agent.Resolve(config.Config{}, name)
		if err != nil {
			t.Fatal(err)
		}
		if got := permission.Evaluate(nil, a.Permissions, "question", ""); got != config.ActionAllow {
			t.Errorf("%s: question = %s, want allow", name, got)
		}
		if !a.ToolEnabled("question") {
			t.Errorf("%s: question tool not enabled", name)
		}
	}
}
