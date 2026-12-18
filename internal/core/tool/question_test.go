package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/question"
	"pgregory.net/rapid"
)

type fataler interface {
	Helper()
	Fatal(args ...any)
}

// runQuestion starts the question tool on m and waits for the pending
// question.
func runQuestion(t fataler, m *question.Manager, ctx context.Context, items []question.Item) (question.Request, <-chan [2]any) {
	t.Helper()
	in, _ := json.Marshal(map[string]any{"questions": items})
	done := make(chan [2]any, 1)
	go func() {
		res, err := Invoke(ctx, NewQuestion(m), Call{ID: "call_1", SessionID: "s", Input: in})
		done <- [2]any{res, err}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if l := m.List("s"); len(l) == 1 {
			return l[0], done
		}
		if time.Now().After(deadline) {
			t.Fatal("no pending question")
		}
		time.Sleep(50 * time.Microsecond)
	}
}

func outcome(ch <-chan [2]any) (Result, error) {
	o := <-ch
	err, _ := o[1].(error)
	return o[0].(Result), err
}

var twoItems = []question.Item{
	{Header: "Database", Text: "Which database?", Options: []question.Option{{Label: "SQLite"}, {Label: "Postgres"}}},
	{Header: "Extras", Text: "Which extras?", Options: []question.Option{{Label: "Auth"}, {Label: "Cache"}}, Multiple: true},
}

func TestQuestionToolReturnsAnswers(t *testing.T) {
	m := question.New(nil)
	req, done := runQuestion(t, m, context.Background(), twoItems)
	if req.CallID != "call_1" || req.Kind != question.KindQuestion || len(req.Items) != 2 {
		t.Fatalf("request = %+v", req)
	}
	if err := m.Answer(req.ID, question.Reply{Answers: [][]string{{"MySQL, typed"}, {}}}); err != nil {
		t.Fatal(err)
	}
	res, err := outcome(done)
	if err != nil || res.IsError {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, want := range []string{"Which database?", "Answer: MySQL, typed", "Which extras?", "Answer: Unanswered"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("text %q lacks %q", res.Text, want)
		}
	}
	if a, ok := res.Metadata["answers"].([][]string); !ok || len(a) != 2 || len(a[1]) != 0 {
		t.Fatalf("metadata = %#v", res.Metadata)
	}
}

func TestQuestionToolDismissal(t *testing.T) {
	m := question.New(nil)
	req, done := runQuestion(t, m, context.Background(), twoItems[:1])
	if err := m.Dismiss(req.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := outcome(done); !errors.Is(err, ErrDeclined) {
		t.Fatalf("plain dismiss err = %v, want ErrDeclined", err)
	}

	req, done = runQuestion(t, m, context.Background(), twoItems[:1])
	if err := m.Dismiss(req.ID, "pick whatever is simplest"); err != nil {
		t.Fatal(err)
	}
	res, err := outcome(done)
	if err != nil || !res.IsError || res.Text != "pick whatever is simplest" {
		t.Fatalf("dismiss with message: res = %+v, err = %v", res, err)
	}
}

func TestQuestionToolAbortDeclines(t *testing.T) {
	m := question.New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	_, done := runQuestion(t, m, ctx, twoItems[:1])
	cancel()
	if _, err := outcome(done); !errors.Is(err, ErrDeclined) {
		t.Fatalf("abort err = %v, want ErrDeclined", err)
	}
	if len(m.List("")) != 0 {
		t.Fatal("question left pending")
	}
}

func TestQuestionToolSchemaLimits(t *testing.T) {
	q := NewQuestion(question.New(nil))
	opts := make([]map[string]any, question.MaxOptions+1)
	for i := range opts {
		opts[i] = map[string]any{"label": fmt.Sprint(i)}
	}
	item := func(header string, options any) map[string]any {
		return map[string]any{"header": header, "text": "q", "options": options}
	}
	five := make([]any, question.MaxItems+1)
	for i := range five {
		five[i] = item("h", []any{})
	}
	for name, in := range map[string]any{
		"none":         map[string]any{"questions": []any{}},
		"five":         map[string]any{"questions": five},
		"long header":  map[string]any{"questions": []any{item(strings.Repeat("h", question.MaxHeader+1), []any{})}},
		"nine options": map[string]any{"questions": []any{item("h", opts)}},
	} {
		raw, _ := json.Marshal(in)
		if err := ValidateInput(q, raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	raw, _ := json.Marshal(map[string]any{"questions": []any{item(strings.Repeat("h", question.MaxHeader), opts[:question.MaxOptions])}})
	if err := ValidateInput(q, raw); err != nil {
		t.Fatalf("limits rejected: %v", err)
	}
}

func TestQuestionToolWithoutManager(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"questions": twoItems[:1]})
	res, err := Invoke(context.Background(), NewQuestion(nil), Call{SessionID: "s", Input: raw})
	if err != nil || !res.IsError {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

// Feature: bellu-agent-parity, Property 14: Question answers round trip
//
// For any valid request and reply, the result lists each answer under its
// question (typed answers included); a plain dismiss or an abort declines
// the call; a dismiss with a message is the call's error result.
//
// **Validates: Requirements 9.3, 9.4**
func TestPropertyQuestionToolRoundTrip(t *testing.T) {
	word := rapid.StringMatching(`[A-Za-z][A-Za-z0-9 ?]{0,20}`)
	rapid.Check(t, func(rt *rapid.T) {
		m := question.New(nil)
		n := rapid.IntRange(1, question.MaxItems).Draw(rt, "n")
		items := make([]question.Item, n)
		for i := range items {
			labels := rapid.SliceOfN(word, 0, question.MaxOptions).Draw(rt, fmt.Sprint("options", i))
			opts := make([]question.Option, len(labels))
			for j, l := range labels {
				opts[j] = question.Option{Label: l}
			}
			items[i] = question.Item{Header: fmt.Sprint("Q", i), Text: fmt.Sprintf("Question %d: %s", i, word.Draw(rt, "text")), Options: opts}
		}
		mode := rapid.IntRange(0, 3).Draw(rt, "mode") // 0 answer, 1 dismiss, 2 dismiss+message, 3 abort
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		req, done := runQuestion(rt, m, ctx, items)

		switch mode {
		case 0:
			answers := rapid.SliceOfN(rapid.SliceOfN(word, 0, 3), n, n).Draw(rt, "answers")
			if err := m.Answer(req.ID, question.Reply{Answers: answers}); err != nil {
				rt.Fatal(err)
			}
			res, err := outcome(done)
			if err != nil || res.IsError {
				rt.Fatalf("res = %+v, err = %v", res, err)
			}
			// Each question is followed by its own answer line.
			rest := res.Text
			for i, it := range items {
				want := "Unanswered"
				if len(answers[i]) > 0 {
					want = strings.Join(answers[i], ", ")
				}
				k := strings.Index(rest, it.Text)
				if k < 0 {
					rt.Fatalf("question %d missing from %q", i, res.Text)
				}
				rest = rest[k+len(it.Text):]
				line := "\n   Answer: " + want + "\n"
				if !strings.HasPrefix(rest, line) {
					rt.Fatalf("question %d: want %q next in %q", i, line, rest)
				}
				rest = rest[len(line):]
			}
		case 1, 3:
			if mode == 1 {
				if err := m.Dismiss(req.ID, ""); err != nil {
					rt.Fatal(err)
				}
			} else {
				cancel()
			}
			if _, err := outcome(done); !errors.Is(err, ErrDeclined) {
				rt.Fatalf("mode %d: err = %v, want ErrDeclined", mode, err)
			}
		case 2:
			msg := word.Draw(rt, "message")
			if err := m.Dismiss(req.ID, msg); err != nil {
				rt.Fatal(err)
			}
			res, err := outcome(done)
			if err != nil || !res.IsError || res.Text != msg {
				rt.Fatalf("res = %+v, err = %v", res, err)
			}
		}
	})
}
