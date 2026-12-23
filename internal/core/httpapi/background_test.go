package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type fakeSubagents struct {
	stopped []string
}

func (f *fakeSubagents) Background(parentID string) []agent.BackgroundChild {
	return []agent.BackgroundChild{{SessionID: "ses_child", ParentID: parentID, Agent: "general"}}
}
func (f *fakeSubagents) IsBackground(context.Context, string) bool { return false }

func (f *fakeSubagents) StopChildren(parentID string) int {
	f.stopped = append(f.stopped, parentID)
	return 1
}

func TestBackgroundListStopAndNotify(t *testing.T) {
	e := newEnv(t)
	subs := &fakeSubagents{}
	e.core.d.Subagents = subs
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))

	l := decode[DataList[agent.BackgroundChild]](t, e.do("GET", "/api/session/"+s.ID+"/background", ""))
	if len(l.Data) != 1 || l.Data[0].ParentID != s.ID {
		t.Fatalf("list = %+v", l)
	}
	if rec := e.do("POST", "/api/session/"+s.ID+"/interrupt", ""); rec.Code != 204 || len(subs.stopped) != 1 {
		t.Fatalf("interrupt: %d stopped %v", rec.Code, subs.stopped)
	}

	// A notice becomes a synthetic user message and starts a turn.
	if err := e.core.Notify(context.Background(), s.ID, "The background subagent finished.", session.Notice{Source: "subagent", State: session.OutcomeCompleted}); err != nil {
		t.Fatal(err)
	}
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs, _ := e.core.d.Store.Messages(context.Background(), s.ID)
	if len(msgs) < 2 || msgs[0].Message.Role != session.RoleUser || !msgs[0].Message.Synthetic {
		t.Fatalf("messages = %+v", msgs)
	}
	if rec := e.do("DELETE", "/api/session/"+s.ID, ""); rec.Code != 204 || len(subs.stopped) != 2 {
		t.Fatalf("delete: %d stopped %v", rec.Code, subs.stopped)
	}
}
