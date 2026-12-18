package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/question"
)

// pendingAsk starts a question on the session and waits until it is listed.
func pendingAsk(t *testing.T, e *env, qm *question.Manager, sid string, n int) (question.Request, <-chan error) {
	t.Helper()
	items := make([]question.Item, n)
	for i := range items {
		items[i] = question.Item{Header: "H", Text: "Q?", Options: []question.Option{{Label: "a"}}}
	}
	done := make(chan error, 1)
	before := len(qm.List(sid))
	go func() {
		_, err := qm.Ask(context.Background(), question.Request{SessionID: sid, Items: items})
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if l := qm.List(sid); len(l) > before {
			return l[len(l)-1], done
		}
		if time.Now().After(deadline) {
			t.Fatal("no pending question")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestQuestionRoutes(t *testing.T) {
	e := newEnv(t)
	qm := question.New(e.bus)
	e.core.d.Questions = qm

	q1, done1 := pendingAsk(t, e, qm, "ses_a", 2)
	q2, done2 := pendingAsk(t, e, qm, "ses_b", 1)

	if got := decode[DataList[question.Request]](t, e.do("GET", "/api/question", "")); len(got.Data) != 2 {
		t.Fatalf("all = %+v", got.Data)
	}
	got := decode[DataList[question.Request]](t, e.do("GET", "/api/question?session=ses_a", ""))
	if len(got.Data) != 1 || got.Data[0].ID != q1.ID || len(got.Data[0].Items) != 2 {
		t.Fatalf("ses_a = %+v", got.Data)
	}

	base := "/api/session/ses_a/question/" + q1.ID
	if rec := e.do("POST", base+"/reply", `{"answers":[["a"]]}`); rec.Code != 400 {
		t.Fatalf("wrong count: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/session/ses_b/question/"+q1.ID+"/reply", `{"answers":[["a"],[]]}`); rec.Code != 404 {
		t.Fatalf("other session: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/session/ses_a/question/que_none/dismiss", `{}`); rec.Code != 404 {
		t.Fatalf("unknown dismiss: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", base+"/reply", `{"answers":[["a","my own words"],[]]}`); rec.Code != 204 {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	if err := <-done1; err != nil {
		t.Fatal(err)
	}
	if rec := e.do("POST", base+"/reply", `{"answers":[["a"],[]]}`); rec.Code != 404 {
		t.Fatalf("second reply: %d", rec.Code)
	}

	if rec := e.do("POST", "/api/session/ses_b/question/"+q2.ID+"/dismiss", `{"message":"skip it"}`); rec.Code != 204 {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body)
	}
	var dm *question.DismissedWithMessage
	if err := <-done2; !errors.As(err, &dm) || dm.Message != "skip it" {
		t.Fatalf("dismiss err = %v", err)
	}
	if got := decode[DataList[question.Request]](t, e.do("GET", "/api/question", "")); len(got.Data) != 0 {
		t.Fatalf("left = %+v", got.Data)
	}

	// question.asked and question.replied were published for both.
	counts := map[string]int{}
	for _, ev := range e.bus.Snapshot() {
		counts[ev.Type]++
	}
	if counts[question.EventAsked] != 2 || counts[question.EventReplied] != 2 {
		t.Fatalf("events = %v", counts)
	}
}

func TestQuestionRoutesWithoutManager(t *testing.T) {
	e := newEnv(t)
	if got := decode[DataList[question.Request]](t, e.do("GET", "/api/question", "")); len(got.Data) != 0 {
		t.Fatalf("list = %+v", got.Data)
	}
	if rec := e.do("POST", "/api/session/s/question/q/reply", `{"answers":[]}`); rec.Code != 404 {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/question?bogus=1", ""); rec.Code != 400 {
		t.Fatalf("bad query: %d", rec.Code)
	}
}
