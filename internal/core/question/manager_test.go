package question

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"pgregory.net/rapid"
)

func items(n int) []Item {
	out := make([]Item, n)
	for i := range out {
		out[i] = Item{Header: "H", Text: "Pick one", Options: []Option{{Label: "a"}, {Label: "b"}}}
	}
	return out
}

type askResult struct {
	reply Reply
	err   error
}

// ask starts Ask in a goroutine and waits until the question is pending.
func ask(t *testing.T, m *Manager, ctx context.Context, r Request) (Request, <-chan askResult) {
	t.Helper()
	ch := make(chan askResult, 1)
	before := len(m.List(r.SessionID))
	go func() {
		rep, err := m.Ask(ctx, r)
		ch <- askResult{rep, err}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if l := m.List(r.SessionID); len(l) > before {
			return l[len(l)-1], ch
		}
		if time.Now().After(deadline) {
			t.Fatal("question never became pending")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAnswerReturnsTypedAnswersAndPublishes(t *testing.T) {
	bus := event.New()
	sub := bus.Subscribe()
	defer sub.Close()
	m := New(bus)
	req, ch := ask(t, m, context.Background(), Request{SessionID: "s1", CallID: "c1", Items: items(2)})
	if req.Kind != KindQuestion || !strings.HasPrefix(req.ID, "que_") {
		t.Fatalf("request = %+v", req)
	}
	answers := [][]string{{"a", "something I typed"}, {}}
	if err := m.Answer(req.ID, Reply{Answers: answers}); err != nil {
		t.Fatal(err)
	}
	got := <-ch
	if got.err != nil || len(got.reply.Answers) != 2 || got.reply.Answers[0][1] != "something I typed" {
		t.Fatalf("reply = %+v, %v", got.reply, got.err)
	}
	if len(m.List("")) != 0 {
		t.Fatal("still pending")
	}
	if err := m.Answer(req.ID, Reply{Answers: answers}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second answer err = %v", err)
	}
	var types []string
	for len(types) < 2 {
		select {
		case ev := <-sub.C:
			types = append(types, ev.Type)
			if ev.Type == EventReplied {
				var rp Replied
				_ = json.Unmarshal(ev.Data, &rp)
				if rp.ID != req.ID || rp.Dismissed || len(rp.Answers) != 2 {
					t.Fatalf("replied = %+v", rp)
				}
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("events = %v", types)
		}
	}
	if types[0] != EventAsked || types[1] != EventReplied {
		t.Fatalf("events = %v", types)
	}
}

func TestWrongAnswerCountLeavesQuestionPending(t *testing.T) {
	m := New(nil)
	req, ch := ask(t, m, context.Background(), Request{SessionID: "s", Items: items(2)})
	for _, bad := range [][][]string{nil, {{"a"}}, {{"a"}, {"b"}, {"c"}}} {
		if err := m.Answer(req.ID, Reply{Answers: bad}); !errors.Is(err, ErrBadReply) {
			t.Fatalf("Answer(%v) err = %v", bad, err)
		}
	}
	long := strings.Repeat("x", MaxAnswer+1)
	if err := m.Answer(req.ID, Reply{Answers: [][]string{{long}, {}}}); !errors.Is(err, ErrBadReply) {
		t.Fatalf("long answer err = %v", err)
	}
	if len(m.List("s")) != 1 {
		t.Fatal("bad reply removed the question")
	}
	if err := m.Answer(req.ID, Reply{Answers: [][]string{{"a"}, {"b"}}}); err != nil {
		t.Fatal(err)
	}
	if r := <-ch; r.err != nil {
		t.Fatal(r.err)
	}
}

func TestDismissWithAndWithoutMessage(t *testing.T) {
	m := New(nil)
	req, ch := ask(t, m, context.Background(), Request{SessionID: "s", Items: items(1)})
	if err := m.Dismiss(req.ID, ""); err != nil {
		t.Fatal(err)
	}
	if r := <-ch; !errors.Is(r.err, ErrDismissed) {
		t.Fatalf("err = %v, want ErrDismissed", r.err)
	}
	req, ch = ask(t, m, context.Background(), Request{SessionID: "s", Items: items(1)})
	if err := m.Dismiss(req.ID, strings.Repeat("x", MaxAnswer+1)); !errors.Is(err, ErrBadReply) {
		t.Fatalf("long message err = %v", err)
	}
	if err := m.Dismiss(req.ID, "not now, use defaults"); err != nil {
		t.Fatal(err)
	}
	var dm *DismissedWithMessage
	if r := <-ch; !errors.As(r.err, &dm) || dm.Message != "not now, use defaults" {
		t.Fatalf("err = %v", r.err)
	}
	if err := m.Dismiss("que_unknown", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown err = %v", err)
	}
}

func TestContextEndDismisses(t *testing.T) {
	bus := event.New()
	sub := bus.Subscribe()
	defer sub.Close()
	m := New(bus)
	ctx, cancel := context.WithCancel(context.Background())
	req, ch := ask(t, m, ctx, Request{SessionID: "s", Items: items(1)})
	cancel()
	if r := <-ch; !errors.Is(r.err, ErrDismissed) {
		t.Fatalf("err = %v", r.err)
	}
	if len(m.List("")) != 0 {
		t.Fatal("still pending after cancel")
	}
	if err := m.Answer(req.ID, Reply{Answers: [][]string{{"a"}}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("late answer err = %v", err)
	}
	for {
		select {
		case ev := <-sub.C:
			if ev.Type == EventReplied {
				var rp Replied
				_ = json.Unmarshal(ev.Data, &rp)
				if !rp.Dismissed {
					t.Fatalf("replied = %+v", rp)
				}
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no question.replied after cancel")
		}
	}
}

func TestTimeoutDismisses(t *testing.T) {
	m := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := m.Ask(ctx, Request{SessionID: "s", Kind: KindWebsearch, Items: items(1)})
	if !errors.Is(err, ErrDismissed) {
		t.Fatalf("err = %v", err)
	}
}

func TestListFiltersBySessionInOrder(t *testing.T) {
	m := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _ := ask(t, m, ctx, Request{SessionID: "s1", Items: items(1)})
	_, _ = ask(t, m, ctx, Request{SessionID: "s2", Items: items(1)})
	c, _ := ask(t, m, ctx, Request{SessionID: "s1", Items: items(1)})
	if l := m.List(""); len(l) != 3 {
		t.Fatalf("all = %d", len(l))
	}
	l := m.List("s1")
	if len(l) != 2 || l[0].ID != a.ID || l[1].ID != c.ID {
		t.Fatalf("s1 = %+v", l)
	}
}

func TestAskRejectsBadRequests(t *testing.T) {
	m := New(nil)
	tooMany := make([]Option, MaxOptions+1)
	for _, its := range [][]Item{
		nil,
		items(MaxItems + 1),
		{{Header: strings.Repeat("h", MaxHeader+1), Text: "q"}},
		{{Header: "h", Text: ""}},
		{{Header: "h", Text: "q", Options: tooMany}},
	} {
		if _, err := m.Ask(context.Background(), Request{SessionID: "s", Items: its}); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("Ask(%d items) err = %v", len(its), err)
		}
	}
	if len(m.List("")) != 0 {
		t.Fatal("a bad request became pending")
	}
}

// Feature: bellu-agent-parity, Property 14: Question answers round trip
// (manager part: the reply comes back unchanged; a wrong count is rejected).
//
// **Validates: Requirements 9.2, 9.3**
func TestPropertyAnswersRoundTrip(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m := New(nil)
		n := rapid.IntRange(1, MaxItems).Draw(rt, "items")
		answers := rapid.SliceOfN(rapid.SliceOfN(rapid.StringN(0, 40, -1), 0, 3), n, n).Draw(rt, "answers")
		wrong := rapid.IntRange(0, MaxItems+1).Filter(func(k int) bool { return k != n }).Draw(rt, "wrong")

		done := make(chan askResult, 1)
		go func() {
			rep, err := m.Ask(context.Background(), Request{SessionID: "s", Items: items(n)})
			done <- askResult{rep, err}
		}()
		var id string
		for id == "" {
			if l := m.List("s"); len(l) == 1 {
				id = l[0].ID
			} else {
				time.Sleep(50 * time.Microsecond)
			}
		}
		if err := m.Answer(id, Reply{Answers: make([][]string, wrong)}); !errors.Is(err, ErrBadReply) {
			rt.Fatalf("wrong count %d for %d items: err = %v", wrong, n, err)
		}
		if err := m.Answer(id, Reply{Answers: answers}); err != nil {
			rt.Fatal(err)
		}
		got := <-done
		if got.err != nil || len(got.reply.Answers) != n {
			rt.Fatalf("reply = %+v, %v", got.reply, got.err)
		}
		for i := range answers {
			if strings.Join(got.reply.Answers[i], "\x00") != strings.Join(answers[i], "\x00") || len(got.reply.Answers[i]) != len(answers[i]) {
				rt.Fatalf("item %d: got %q, want %q", i, got.reply.Answers[i], answers[i])
			}
		}
	})
}
