package agent_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

func subagentHost(t *testing.T, p provider.Provider) (*agent.SubagentHost, *session.Store, string) {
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
	st := session.NewStore(db, event.New())
	parent, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	h := &agent.SubagentHost{
		Store: st, Provider: p, Model: "fake/m",
		Config: func() config.Config {
			return config.Config{Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent, Description: "helps"}}}
		},
	}
	return h, st, parent.ID
}

func TestTaskToolReturnsChildFinalText(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "child answer"}}})
	h, st, parentID := subagentHost(t, p)
	task := tool.NewTask(h)
	in, _ := json.Marshal(map[string]string{"agent": "helper", "description": "do it", "prompt": "go"})
	res, err := tool.Invoke(context.Background(), task, tool.Call{ID: "c1", SessionID: parentID, Input: in})
	if err != nil || res.IsError || res.Text != "child answer" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	childID, _ := res.Metadata["session_id"].(string)
	child, err := st.GetSession(context.Background(), childID)
	if err != nil || child.ParentID != parentID {
		t.Fatalf("child=%+v err=%v", child, err)
	}
	bad, _ := json.Marshal(map[string]string{"agent": "nope", "prompt": "go"})
	if res, _ := tool.Invoke(context.Background(), task, tool.Call{SessionID: parentID, Input: bad}); !res.IsError {
		t.Fatalf("unknown agent must be an error result: %+v", res)
	}
}

func TestTaskToolParentAbortStopsChild(t *testing.T) {
	bp := blockingProvider{started: make(chan struct{}, 1)}
	h, st, parentID := subagentHost(t, bp)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go"})
		done <- err
	}()
	<-bp.started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after abort")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not stop")
	}
	list, _ := st.ListSessions(context.Background(), "prj_1")
	for _, s := range list {
		if s.ParentID == parentID {
			msgs, _ := st.Messages(context.Background(), s.ID)
			if len(msgs) < 2 || msgs[1].Message.Outcome != session.OutcomeAborted {
				t.Fatalf("child not aborted: %+v", msgs)
			}
		}
	}
}
