package httpapi

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestInboxUpdateTextAndMove(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	ctx := context.Background()
	var ids []string
	for _, tx := range []string{"a", "b", "c"} {
		it, err := e.core.d.Store.AddInbox(ctx, session.InboxItem{SessionID: s.ID, Text: tx, Delivery: session.DeliveryQueue})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	base := "/api/session/" + s.ID + "/inbox/"
	rec := e.do("PATCH", base+ids[0], `{"text":"  edited "}`)
	if rec.Code != 200 || decode[session.InboxItem](t, rec).Text != "  edited " {
		t.Fatalf("text: %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{`{}`, `{"text":"   "}`, `{"move":"left"}`, `{"delivery":"soon"}`} {
		if rec = e.do("PATCH", base+ids[0], body); rec.Code != 400 {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	rec = e.do("PATCH", base+ids[2], `{"move":"up"}`)
	if rec.Code != 200 || decode[session.InboxItem](t, rec).Seq != 2 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	items := decode[DataList[session.InboxItem]](t, e.do("GET", "/api/session/"+s.ID+"/inbox", "")).Data
	if len(items) != 3 || items[0].ID != ids[0] || items[1].ID != ids[2] || items[2].ID != ids[1] {
		t.Fatalf("order: %+v", items)
	}
	// At the top end a move up changes nothing.
	if rec = e.do("PATCH", base+ids[0], `{"move":"up"}`); rec.Code != 200 || decode[session.InboxItem](t, rec).Seq != 1 {
		t.Fatalf("end move: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("DELETE", base+ids[1], ""); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	for _, body := range []string{`{"text":"x"}`, `{"move":"down"}`} {
		if rec = e.do("PATCH", base+ids[1], body); rec.Code != 409 {
			t.Fatalf("cancelled %s: %d", body, rec.Code)
		}
	}
	if rec = e.do("PATCH", base+"inb_missing", `{"text":"x"}`); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}
