package httpapi

import "testing"

func TestSessionContextRoute(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	rec := e.do("GET", "/api/session/"+s.ID+"/context", "")
	if rec.Code != 200 {
		t.Fatalf("context: %d %s", rec.Code, rec.Body)
	}
	got := decode[SessionContext](t, rec)
	if len(got.Parts) != 7 || got.Parts[0].Kind != "system" || got.Parts[6].Kind != "conversation" {
		t.Fatalf("parts: %+v", got.Parts)
	}
	sum := 0
	for _, p := range got.Parts {
		sum += p.Tokens
	}
	if sum != got.Used || got.Used <= 0 {
		t.Fatalf("parts add to %d, used %d", sum, got.Used)
	}
	if rec := e.do("GET", "/api/session/ses_missing/context", ""); rec.Code != 404 {
		t.Fatalf("missing session: %d", rec.Code)
	}
}
