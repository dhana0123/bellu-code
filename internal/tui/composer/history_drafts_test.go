package composer

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
)

type nowClock struct{ t time.Time }

func (c *nowClock) Now() time.Time { return c.t }

func TestHistoryNavigation(t *testing.T) {
	st := statefiles.NewMemory()
	h := NewHistory(st, "p")
	if _, ok := h.Previous("x"); ok {
		t.Fatal("empty history moved")
	}
	for i := 0; i < 120; i++ {
		h.Add(fmt.Sprint("p", i))
	}
	got, _ := h.Previous("typed")
	if got != "p119" {
		t.Fatal(got)
	}
	for i := 0; i < 99; i++ {
		h.Previous("")
	}
	if got, ok := h.Previous("z"); ok || got != "z" {
		t.Fatal("oldest end changed input")
	}
	for i := 0; i < 99; i++ {
		h.Next("")
	}
	if got, ok := h.Next(""); !ok || got != "typed" {
		t.Fatal(got)
	}
	if got, ok := h.Next("typed"); ok || got != "typed" {
		t.Fatal("newest end changed input")
	}
}

func TestDraftsDebounce(t *testing.T) {
	st := statefiles.NewMemory()
	c := &nowClock{t: time.Unix(100, 0)}
	d := NewDrafts(st, c, "s1")
	d.Edit("a")
	c.t = c.t.Add(900 * time.Millisecond)
	d.Edit("ab")
	c.t = c.t.Add(900 * time.Millisecond)
	if d.Tick() || st.Draft("s1") != "" {
		t.Fatal("saved early")
	}
	c.t = c.t.Add(100 * time.Millisecond)
	if !d.Tick() {
		t.Fatal("not saved")
	}
	if NewDrafts(st, c, "s1").Restore() != "ab" {
		t.Fatal("restore")
	}
	d.Clear()
	if st.Draft("s1") != "" {
		t.Fatal("clear")
	}
}

func TestQueueCap(t *testing.T) {
	var q Queue
	for i := 0; i < QueueLimit; i++ {
		if err := q.Add(PromptRequest{Text: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.Add(PromptRequest{Text: "x"}); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	if q.Len() != 20 || q.Items()[0].Text != "0" || q.Items()[19].Text != "19" {
		t.Fatal("order")
	}
}

func TestStatusRefresh(t *testing.T) {
	c := &nowClock{t: time.Unix(100, 0)}
	cur := Status{Agent: "build", Model: "m1"}
	var fail error
	s := NewStatusLine(func(context.Context, string) (Status, error) { return cur, fail }, c, "s")
	if !s.Poll(context.Background()) {
		t.Fatal("first")
	}
	cur.Model = "m2"
	if s.Poll(context.Background()) {
		t.Fatal("polled before interval")
	}
	c.t = c.t.Add(StatusInterval)
	if !s.Poll(context.Background()) {
		t.Fatal("no refresh")
	}
	fail = errors.New("down")
	c.t = c.t.Add(StatusInterval)
	s.Poll(context.Background())
	if got, err := s.Current(); err == nil || got.Model != "m2" {
		t.Fatal("old value not kept")
	}
}
