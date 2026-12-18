package httpapi

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// gate is a "read" tool whose first call waits for release, so a turn stays
// busy while the test sends prompts.
type gate struct {
	once             sync.Once
	started, release chan struct{}
}

func (*gate) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "read"}} }
func (g *gate) Run(ctx context.Context, _ provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	first := false
	g.once.Do(func() { first = true; close(g.started) })
	if first {
		select {
		case <-g.release:
		case <-ctx.Done():
			return agent.ToolOutput{}, ctx.Err()
		}
	}
	return agent.ToolOutput{Text: "ok"}, nil
}

func TestBusyPromptIsAcceptedIntoInbox(t *testing.T) {
	e := newEnv(t)
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	e.core.d.Runner.Tools = g
	e.core.d.Runner.Provider = fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
	)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	base := "/api/session/" + s.ID
	rec := e.do("POST", base+"/prompt", `{"text":"first","model":{"provider_id":"fake","model_id":"m"}}`)
	first := decode[PromptAccepted](t, rec)
	if rec.Code != 202 || first.InboxID == "" || first.TurnID == "" || first.MessageID == "" {
		t.Fatalf("first prompt: %d %s", rec.Code, rec.Body)
	}
	<-g.started

	// While the turn runs, prompts are accepted: 202 with an inbox id and no turn.
	rec = e.do("POST", base+"/prompt", `{"text":"steer me"}`)
	steer := decode[PromptAccepted](t, rec)
	if rec.Code != 202 || steer.InboxID == "" || steer.TurnID != "" {
		t.Fatalf("busy prompt: %d %s", rec.Code, rec.Body)
	}
	rec = e.do("POST", base+"/prompt", `{"text":"later","delivery":"queue"}`)
	queued := decode[PromptAccepted](t, rec)
	if rec.Code != 202 || queued.InboxID == "" || queued.TurnID != "" {
		t.Fatalf("queued prompt: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("POST", base+"/prompt", `{"text":"x","delivery":"soon"}`); rec.Code != 400 {
		t.Fatalf("bad delivery: %d %s", rec.Code, rec.Body)
	}
	items := decode[DataList[session.InboxItem]](t, e.do("GET", base+"/inbox", ""))
	if len(items.Data) != 2 || items.Data[0].Delivery != session.DeliverySteer || items.Data[1].Delivery != session.DeliveryQueue {
		t.Fatalf("inbox = %+v", items.Data)
	}
	if rec = e.do("POST", base+"/resume", `{}`); rec.Code != 409 {
		t.Fatalf("resume while busy: %d %s", rec.Code, rec.Body)
	}

	item := base + "/inbox/" + queued.InboxID
	rec = e.do("PATCH", item, `{"delivery":"steer"}`)
	if rec.Code != 200 || decode[session.InboxItem](t, rec).Delivery != session.DeliverySteer {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("PATCH", item, `{"delivery":"soon"}`); rec.Code != 400 {
		t.Fatalf("bad update: %d", rec.Code)
	}
	if rec = e.do("DELETE", item, ""); rec.Code != 204 {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("DELETE", item, ""); rec.Code != 409 {
		t.Fatalf("cancel again: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("PATCH", item, `{"delivery":"queue"}`); rec.Code != 409 {
		t.Fatalf("update cancelled: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("DELETE", base+"/inbox/inb_missing", ""); rec.Code != 404 {
		t.Fatalf("cancel unknown: %d", rec.Code)
	}
	other := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if rec = e.do("DELETE", "/api/session/"+other.ID+"/inbox/"+steer.InboxID, ""); rec.Code != 404 {
		t.Fatalf("cancel via other session: %d", rec.Code)
	}

	close(g.release)
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if got := decode[DataList[session.InboxItem]](t, e.do("GET", base+"/inbox", "")); len(got.Data) != 0 {
		t.Fatalf("inbox after turn = %+v", got.Data)
	}
	users := func() []string {
		var out []string
		for _, m := range decode[DataList[session.MessageWithParts]](t, e.do("GET", base+"/message", "")).Data {
			if m.Message.Role == session.RoleUser {
				out = append(out, m.Message.TurnID)
			}
		}
		return out
	}
	if u := users(); len(u) != 2 || u[0] != first.TurnID || u[1] != first.TurnID {
		t.Fatalf("user messages in turns %q", u)
	}

	// Resume on an idle session with nothing pending runs one more step
	// without a new user message.
	rec = e.do("POST", base+"/resume", `{}`)
	res := decode[PromptAccepted](t, rec)
	if rec.Code != 202 || res.TurnID == "" || res.InboxID != "" {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if u := users(); len(u) != 2 {
		t.Fatalf("resume added a user message: %q", u)
	}
	if rec = e.do("POST", "/api/session/ses_missing/resume", `{}`); rec.Code != 404 {
		t.Fatalf("resume missing: %d", rec.Code)
	}
	if rec = e.do("GET", "/api/session/ses_missing/inbox", ""); rec.Code != 404 {
		t.Fatalf("inbox missing: %d", rec.Code)
	}
	if rec = e.do("POST", "/api/session/"+other.ID+"/resume", `{}`); rec.Code != 400 {
		t.Fatalf("resume empty session: %d %s", rec.Code, rec.Body)
	}
}
