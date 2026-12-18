package httpapi

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// A session whose claim another live process holds answers prompts and
// resumes with 409 session_busy_elsewhere; once that claim is orphaned,
// Recover resumes the turn with the session's model.
func TestClaimBusyElsewhereAndRecover(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.core.d.Runner.Instance = "ins_me"
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	base := "/api/session/" + s.ID
	st := e.core.d.Store
	if err := st.ClaimSession(ctx, session.Claim{SessionID: s.ID, Instance: "ins_other"}); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{base + "/prompt": `{"text":"hi"}`, base + "/resume": `{}`} {
		rec := e.do("POST", path, body)
		body := decode[ErrorBody](t, rec)
		if rec.Code != 409 || body.Error.Code != CodeSessionBusyElsewhere {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if items, _ := st.PendingInbox(ctx, s.ID); len(items) != 0 {
		t.Fatalf("rejected prompt stored: %+v", items)
	}
	// A fresh claim is not recovered.
	if res, err := e.core.Recover(ctx); err != nil || len(res) != 0 {
		t.Fatalf("recover fresh = %+v %v", res, err)
	}

	// The other process dies: its heartbeat ages past ClaimStale.
	db, err := session.Open(ctx, filepath.Join(e.dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := time.Now().Add(-session.ClaimStale - time.Second).UnixMilli()
	if _, err := db.Exec(`UPDATE session_claim SET heartbeat = ? WHERE session_id = ?`, old, s.ID); err != nil {
		t.Fatal(err)
	}
	res, err := e.core.Recover(ctx)
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Failed || res[0].MessageID == "" {
		t.Fatalf("recover = %+v %v", res, err)
	}
	rn, _ := e.core.existingRunner(s.ID)
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := rn.Wait(wctx); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.Messages(ctx, s.ID)
	if len(msgs) != 2 || !msgs[0].Message.Synthetic || msgs[1].Message.Outcome != session.OutcomeCompleted {
		t.Fatalf("messages = %+v", msgs)
	}
	if _, held, _ := st.GetClaim(ctx, s.ID); held {
		t.Fatal("claim kept after the resumed turn completed")
	}
	if rec := e.do("POST", base+"/prompt", `{"text":"again"}`); rec.Code != 202 {
		t.Fatalf("prompt after recovery: %d %s", rec.Code, rec.Body)
	}
	if err := rn.Wait(wctx); err != nil {
		t.Fatal(err)
	}
}
