package httpapi

import (
	"strings"
	"testing"
)

func TestSessionSummaryRoute(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	if rec := e.do("POST", "/api/session/"+s.ID+"/summary", ""); rec.Code != 409 || !strings.Contains(rec.Body.String(), "no conversation") {
		t.Fatalf("empty session: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/session/ses_missing/summary", ""); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
}
