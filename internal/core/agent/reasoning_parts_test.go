package agent_test

import (
	"context"
	"encoding/json"
	"iter"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

type reasoningData struct {
	Text     string `json:"text"`
	Redacted bool   `json:"redacted"`
	Start    *int64 `json:"time_start"`
	End      *int64 `json:"time_end"`
}

// reasoningParts returns the stored reasoning parts of the session in order.
func reasoningParts(t *testing.T, st *session.Store, sid string) ([]session.Part, []reasoningData) {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var parts []session.Part
	var data []reasoningData
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type != session.PartReasoning {
				continue
			}
			var d reasoningData
			if err := json.Unmarshal(p.Data, &d); err != nil {
				t.Fatal(err)
			}
			parts, data = append(parts, p), append(data, d)
		}
	}
	return parts, data
}

// Signed, back-to-back and redacted thinking blocks each become one part
// with their secret; secrets never reach the bus (Req 5.3, 5.5, 5.8, 5.9).
func TestReasoningEndAndRedactedParts(t *testing.T) {
	ctx := context.Background()
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ReasoningDelta{Text: "one"}, provider.ReasoningEnd{Signature: "SIG-ONE"},
		provider.ReasoningDelta{Text: "two"}, provider.ReasoningEnd{},
		provider.RedactedReasoning{Data: "REDACTED-DATA"},
		provider.ReasoningEnd{Signature: "SIG-EMPTY"},
		provider.ReasoningDelta{Text: "open"},
		provider.TextDelta{Text: "hi"},
		provider.Finish{Reason: provider.FinishStop},
	}})
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	evs := drain(t, sub)
	waitIdle(t, r)

	parts, data := reasoningParts(t, st, sid)
	if len(parts) != 5 {
		t.Fatalf("reasoning parts = %d, want 5: %+v", len(parts), data)
	}
	want := []struct {
		text, sig, red string
		redacted       bool
	}{
		{"one", "SIG-ONE", "", false},
		{"two", "", "", false},
		{"", "", "REDACTED-DATA", true},
		{"", "SIG-EMPTY", "", false},
		{"open", "", "", false},
	}
	for i, w := range want {
		d, sec := data[i], parts[i].Secret
		if d.Text != w.text || d.Redacted != w.redacted {
			t.Fatalf("part %d data = %s", i, parts[i].Data)
		}
		var sig, red string
		if sec != nil {
			sig, red = sec.Signature, sec.RedactedData
		}
		if sig != w.sig || red != w.red {
			t.Fatalf("part %d secret = %+v", i, sec)
		}
		if d.Start == nil || d.End == nil || *d.End < *d.Start {
			t.Fatalf("part %d times = %s", i, parts[i].Data)
		}
		if w.redacted && *d.Start != *d.End {
			t.Fatalf("redacted part times = %s", parts[i].Data)
		}
	}
	for _, ev := range evs {
		raw := string(ev.Data)
		for _, secret := range []string{"SIG-ONE", "SIG-EMPTY", "REDACTED-DATA"} {
			if strings.Contains(raw, secret) {
				t.Fatalf("%s leaks %s: %s", ev.Type, secret, raw)
			}
		}
	}
}

// A ReasoningEnd with nothing open and no signature, and a redacted block
// with no data, add no part.
func TestReasoningEndWithoutOpenPartIsIgnored(t *testing.T) {
	ctx := context.Background()
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ReasoningEnd{},
		provider.RedactedReasoning{},
		provider.TextDelta{Text: "hi"},
		provider.Finish{Reason: provider.FinishStop},
	}})
	r, st, bus, sid := setup(t, p)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	drain(t, sub)
	waitIdle(t, r)
	if parts, _ := reasoningParts(t, st, sid); len(parts) != 0 {
		t.Fatalf("reasoning parts = %d, want 0", len(parts))
	}
}

// reasoningBlockProvider streams one reasoning delta and blocks until the
// turn is aborted.
type reasoningBlockProvider struct{ started chan struct{} }

func (reasoningBlockProvider) ID() string             { return "fake" }
func (reasoningBlockProvider) NeedsCredentials() bool { return false }
func (b reasoningBlockProvider) Stream(ctx context.Context, _ provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		if !yield(provider.ReasoningDelta{Text: "thinking"}, nil) {
			return
		}
		close(b.started)
		<-ctx.Done()
		yield(nil, ctx.Err())
	}
}

// A turn aborted while a reasoning block is open still sets time_end on it
// and publishes the closed part (Req 4.7).
func TestAbortDuringReasoningSetsTimeEnd(t *testing.T) {
	b := reasoningBlockProvider{started: make(chan struct{})}
	r, st, bus, sid := newAbortRunner(t, b, nil)
	sub := bus.Subscribe()
	defer sub.Close()
	if _, err := r.Start(context.Background(), abortPrompt()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.started:
	case <-time.After(5 * time.Second):
		t.Fatal("stream never started")
	}
	r.Interrupt()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	parts, data := reasoningParts(t, st, sid)
	if len(parts) != 1 || data[0].Text != "thinking" || data[0].Start == nil || data[0].End == nil || *data[0].End < *data[0].Start {
		t.Fatalf("reasoning parts = %+v", data)
	}
	closed := false
	for _, ev := range drain(t, sub) {
		if ev.Type == event.TypeMessagePartUpdate && strings.Contains(string(ev.Data), parts[0].ID) &&
			strings.Contains(string(ev.Data), "time_end") {
			closed = true
		}
	}
	if !closed {
		t.Fatal("no message.part.updated with time_end for the aborted reasoning part")
	}
}
