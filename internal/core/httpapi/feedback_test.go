package httpapi

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestMessageFeedbackRoutes(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	for id, role := range map[string]string{"msg_u": session.RoleUser, "msg_a": session.RoleAssistant} {
		if err := e.core.d.Store.AppendMessage(context.Background(), session.Message{ID: id, SessionID: s.ID, Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/session/" + s.ID
	put := func(mid, body string) int { return e.do("PUT", base+"/message/"+mid+"/feedback", body).Code }
	list := func() []session.Feedback {
		rec := e.do("GET", base+"/feedback", "")
		if rec.Code != 200 {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return decode[DataList[session.Feedback]](t, rec).Data
	}

	if rec := e.do("PUT", base+"/message/msg_a/feedback", `{"value":"good"}`); rec.Code != 200 || decode[session.Feedback](t, rec).Value != "good" {
		t.Fatalf("set good: %d %s", rec.Code, rec.Body)
	}
	if put("msg_a", `{"value":"bad"}`) != 200 {
		t.Fatal("set bad")
	}
	if l := list(); len(l) != 1 || l[0].Value != "bad" {
		t.Fatalf("bad should replace good: %+v", l)
	}
	if put("msg_a", `{"value":"meh"}`) != 400 {
		t.Fatal("invalid value should be 400")
	}
	if put("msg_missing", `{"value":"good"}`) != 404 {
		t.Fatal("unknown message should be 404")
	}
	if put("msg_u", `{"value":"good"}`) != 404 {
		t.Fatal("user message should be 404")
	}
	if rec := e.do("DELETE", base+"/message/msg_u/feedback", ""); rec.Code != 404 {
		t.Fatalf("delete user message: %d", rec.Code)
	}
	if rec := e.do("DELETE", base+"/message/msg_a/feedback", ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := e.do("DELETE", base+"/message/msg_a/feedback", ""); rec.Code != 204 {
		t.Fatalf("delete when none: %d", rec.Code)
	}
	if l := list(); len(l) != 0 {
		t.Fatalf("want empty: %+v", l)
	}
	if rec := e.do("GET", "/api/session/ses_missing/feedback", ""); rec.Code != 404 {
		t.Fatalf("list missing session: %d", rec.Code)
	}
	if put2 := e.do("PUT", "/api/session/ses_missing/message/msg_a/feedback", `{"value":"good"}`); put2.Code != 404 {
		t.Fatalf("missing session: %d", put2.Code)
	}
}
