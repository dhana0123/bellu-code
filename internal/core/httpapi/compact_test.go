package httpapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestSessionCompact(t *testing.T) {
	e := newEnv(t)
	// A tail of 0 tokens lets the short history be summarised.
	e.core.d.Runner.Compaction = &agent.CompactionSettings{Auto: true}
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi","model":{"provider_id":"fake","model_id":"m"}}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	rec := e.do("POST", "/api/session/"+s.ID+"/compact", `{}`)
	if rec.Code != 202 {
		t.Fatalf("compact: %d %s", rec.Code, rec.Body)
	}
	acc := decode[CompactAccepted](t, rec)
	if acc.InboxID == "" {
		t.Fatalf("accepted = %+v", acc)
	}
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	it, err := e.core.d.Store.GetInbox(ctx, acc.InboxID)
	if err != nil || it.Kind != session.InboxCompact || it.Delivery != session.DeliverySteer || it.Status != session.InboxDelivered {
		t.Fatalf("item = %+v, %v", it, err)
	}
	var got []string
	for _, ev := range e.bus.Snapshot() {
		if ev.Type == event.TypeCompactionStarted || ev.Type == event.TypeCompactionEnded || ev.Type == event.TypeCompactionFailed {
			var d CompactionData
			if err := json.Unmarshal(ev.Data, &d); err != nil {
				t.Fatal(err)
			}
			if d.Reason != agent.CompactManual || d.InboxID != acc.InboxID || d.SessionID != s.ID {
				t.Fatalf("%s = %+v", ev.Type, d)
			}
			got = append(got, ev.Type)
		}
	}
	if len(got) != 2 || got[1] != event.TypeCompactionEnded {
		t.Fatalf("events = %q", got)
	}

	if rec = e.do("POST", "/api/session/"+s.ID+"/compact", `{"delivery":"later"}`); rec.Code != 400 {
		t.Fatalf("bad delivery: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("POST", "/api/session/ses_missing/compact", `{}`); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
}
