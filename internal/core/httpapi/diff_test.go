package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func waitIdle(t *testing.T, e *env, id string) {
	t.Helper()
	rn, ok := e.core.existingRunner(id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRevertHidesUnrevertShowsAndPromptCommits(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	acc := decode[PromptAccepted](t, e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"one","model":{"provider_id":"fake","model_id":"m"}}`))
	waitIdle(t, e, s.ID)

	rec := e.do("POST", "/api/session/"+s.ID+"/revert", `{"message_id":"`+acc.MessageID+`"}`)
	if rec.Code != 200 {
		t.Fatalf("revert: %d %s", rec.Code, rec.Body)
	}
	if got := decode[SessionInfo](t, rec); got.Revert == nil || got.Revert.Tracked {
		t.Fatalf("revert without snapshots must not be tracked: %+v", got.Revert)
	}
	if got := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message", "")); len(got.Data) != 0 {
		t.Fatalf("visible = %d", len(got.Data))
	}
	if got := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message?include_reverted=true", "")); len(got.Data) != 2 {
		t.Fatalf("with reverted = %d", len(got.Data))
	}
	if rec := e.do("POST", "/api/session/"+s.ID+"/unrevert", ""); rec.Code != 200 || decode[SessionInfo](t, rec).Revert != nil {
		t.Fatalf("unrevert: %d %s", rec.Code, rec.Body)
	}
	if got := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message", "")); len(got.Data) != 2 {
		t.Fatalf("after unrevert = %d", len(got.Data))
	}

	// Revert again, then a new prompt commits it: the old turn is deleted.
	if rec := e.do("POST", "/api/session/"+s.ID+"/revert", `{"message_id":"`+acc.MessageID+`"}`); rec.Code != 200 {
		t.Fatalf("revert: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"two"}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	waitIdle(t, e, s.ID)
	got := decode[DataList[session.MessageWithParts]](t, e.do("GET", "/api/session/"+s.ID+"/message?include_reverted=true", ""))
	if len(got.Data) != 2 || got.Data[0].Message.ID == acc.MessageID {
		t.Fatalf("after commit = %+v", got.Data)
	}
	if rec := e.do("POST", "/api/session/"+s.ID+"/revert", `{"message_id":"msg_missing"}`); rec.Code != 404 {
		t.Fatalf("unknown message: %d", rec.Code)
	}
}

func TestDiffDisabledWithoutSnapshots(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	rec := e.do("GET", "/api/session/"+s.ID+"/diff", "")
	if rec.Code != 200 {
		t.Fatalf("diff: %d %s", rec.Code, rec.Body)
	}
	d := decode[SessionDiff](t, rec)
	if d.Mode != "disabled" || len(d.Files) != 0 {
		t.Fatalf("diff = %+v", d)
	}
	if rec := e.do("GET", "/api/session/ses_missing/diff", ""); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
}
