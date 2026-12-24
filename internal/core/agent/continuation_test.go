package agent_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// runScript runs one prompt against the scripted turns and returns the
// stored messages.
func runScript(t *testing.T, turns ...fake.Turn) (*fake.Provider, []session.MessageWithParts, *event.Bus) {
	t.Helper()
	p := fake.New(turns...)
	r, st, bus, sid := retryRunner(t, p, nil, &fakeClock{})
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	_ = r.Wait(context.Background())
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	return p, msgs, bus
}

func partText(t *testing.T, m session.MessageWithParts) string {
	t.Helper()
	for _, p := range m.Parts {
		if p.Type == session.PartText {
			var d struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(p.Data, &d)
			return d.Text
		}
	}
	return ""
}

// shape lists each message as u (user), s (synthetic user) or a:<outcome>.
func shape(msgs []session.MessageWithParts) []string {
	var out []string
	for _, m := range msgs {
		switch {
		case m.Message.Role == session.RoleUser && m.Message.Synthetic:
			out = append(out, "s")
		case m.Message.Role == session.RoleUser:
			out = append(out, "u")
		default:
			out = append(out, "a:"+m.Message.Outcome+":"+m.Message.FinishReason)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func lastErrorKind(bus *event.Bus) provider.ErrKind {
	var kind provider.ErrKind
	for _, e := range bus.Snapshot() {
		if e.Type != event.TypeSessionError {
			continue
		}
		var d struct {
			Error provider.Error `json:"error"`
		}
		_ = json.Unmarshal(e.Data, &d)
		kind = d.Error.Kind
	}
	return kind
}

func TestPartialOutputRetryAddsContinue(t *testing.T) {
	p, msgs, _ := runScript(t,
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "half"}}, Err: retryErr(provider.KindDropped)},
		fake.Ended(provider.FinishStop, "rest"))
	want := []string{"u", "a:failed:", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	if partText(t, msgs[1]) != "half" {
		t.Fatal("the partial reply must be kept")
	}
	cont := partText(t, msgs[2])
	if cont == "" {
		t.Fatal("continue message without text")
	}
	// The retry request carries the partial reply, then the continue
	// message as plain user text.
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	m := reqs[1].Messages
	if len(m) < 2 || m[len(m)-2].Role != provider.RoleAssistant || m[len(m)-2].Text != "half" ||
		m[len(m)-1].Role != provider.RoleUser || m[len(m)-1].Text != cont {
		t.Fatalf("retry request messages = %+v", m)
	}
}

func TestLengthAddsSplitAndContinues(t *testing.T) {
	_, msgs, bus := runScript(t,
		fake.Ended(provider.FinishLength, "a"),
		fake.Ended(provider.FinishLength, "b"),
		fake.Ended(provider.FinishStop, "c"))
	want := []string{"u", "a:completed:length", "s", "a:completed:length", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	if partText(t, msgs[2]) == "" || partText(t, msgs[2]) != partText(t, msgs[4]) {
		t.Fatal("split messages must carry the same text")
	}
	if partText(t, msgs[2]) == partText(t, msgs[0]) {
		t.Fatal("split message must not repeat the prompt")
	}
	if count(bus, event.TypeSessionError) != 0 {
		t.Fatal("two length finishes must not fail the turn")
	}
}

func TestThirdLengthInARowFails(t *testing.T) {
	p, msgs, bus := runScript(t, fake.Ended(provider.FinishLength, "x"))
	want := []string{"u", "a:completed:length", "s", "a:completed:length", "s", "a:completed:length"}
	if got := shape(msgs); !equal(got, want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	if len(p.Requests()) != 3 {
		t.Fatalf("requests = %d", len(p.Requests()))
	}
	if k := lastErrorKind(bus); k != provider.KindOutputLimit {
		t.Fatalf("error kind = %q", k)
	}
}

func TestLengthRowResetByOtherFinish(t *testing.T) {
	call := provider.ToolCall{ID: "c1", Name: "nope", Arguments: []byte(`{}`)}
	_, msgs, bus := runScript(t,
		fake.Ended(provider.FinishLength, "a"),
		fake.Ended(provider.FinishLength, "b"),
		fake.Turn{Parts: []provider.Part{call, provider.Finish{Reason: provider.FinishToolCalls}}},
		fake.Ended(provider.FinishLength, "c"),
		fake.Ended(provider.FinishStop, "d"))
	if count(bus, event.TypeSessionError) != 0 {
		t.Fatalf("turn failed: %v", shape(msgs))
	}
	if got := shape(msgs); got[len(got)-1] != "a:completed:stop" {
		t.Fatalf("messages = %v", got)
	}
}

func TestUnknownFinishIsRetried(t *testing.T) {
	p, msgs, _ := runScript(t,
		fake.Ended(provider.FinishUnknown, ""),
		fake.Ended(provider.FinishStop, "ok"))
	want := []string{"u", "a:failed:", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) || len(p.Requests()) != 2 {
		t.Fatalf("messages = %v, requests %d", got, len(p.Requests()))
	}
}

func TestMissingFinishIsRetriedWithContinue(t *testing.T) {
	p, msgs, _ := runScript(t,
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "part"}}, NoFinish: true},
		fake.Ended(provider.FinishStop, "ok"))
	want := []string{"u", "a:failed:", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) || len(p.Requests()) != 2 {
		t.Fatalf("messages = %v, requests %d", got, len(p.Requests()))
	}
}

func TestEmptyResponseContinues(t *testing.T) {
	p, msgs, bus := runScript(t,
		fake.Ended(provider.FinishStop, ""),
		fake.Ended(provider.FinishStop, "ok"))
	want := []string{"u", "a:completed:stop", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) || len(p.Requests()) != 2 {
		t.Fatalf("messages = %v, requests %d", got, len(p.Requests()))
	}
	if partText(t, msgs[2]) != "Your previous response had no visible output. Continue and produce a visible response." {
		t.Fatalf("continuation text = %q", partText(t, msgs[2]))
	}
	if count(bus, event.TypeSessionError) != 0 {
		t.Fatal("one empty response must not fail the turn")
	}
}

func TestTwoEmptyResponsesStillContinue(t *testing.T) {
	_, msgs, bus := runScript(t,
		fake.Ended(provider.FinishStop, "  \n"),
		fake.Ended(provider.FinishStop, ""),
		fake.Ended(provider.FinishStop, "ok"))
	want := []string{"u", "a:completed:stop", "s", "a:completed:stop", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	if count(bus, event.TypeSessionError) != 0 {
		t.Fatal("two empty responses must not fail the turn")
	}
}

func TestThirdEmptyResponseInARowFails(t *testing.T) {
	p, msgs, bus := runScript(t, fake.Ended(provider.FinishStop, ""))
	want := []string{"u", "a:completed:stop", "s", "a:completed:stop", "s", "a:completed:stop"}
	if got := shape(msgs); !equal(got, want) || len(p.Requests()) != 3 {
		t.Fatalf("messages = %v, requests %d", got, len(p.Requests()))
	}
	if count(bus, event.TypeSessionError) != 1 {
		t.Fatal("the third empty response must fail the turn")
	}
}

func TestEmptyRowResetByNonEmpty(t *testing.T) {
	call := provider.ToolCall{ID: "c1", Name: "nope", Arguments: []byte(`{}`)}
	_, msgs, bus := runScript(t,
		fake.Ended(provider.FinishStop, ""),
		fake.Ended(provider.FinishStop, ""),
		fake.Turn{Parts: []provider.Part{call, provider.Finish{Reason: provider.FinishToolCalls}}},
		fake.Ended(provider.FinishStop, ""),
		fake.Ended(provider.FinishStop, ""),
		fake.Ended(provider.FinishStop, "done"))
	if count(bus, event.TypeSessionError) != 0 {
		t.Fatalf("turn failed: %v", shape(msgs))
	}
	if got := shape(msgs); got[len(got)-1] != "a:completed:stop" {
		t.Fatalf("messages = %v", got)
	}
}
