package agent_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// keepNone sets a tail of 0 tokens so that only the latest user message is
// kept verbatim; the tiny windows of these tests cannot hold the default tail.
func keepNone(d *agent.Deps) {
	d.Compaction = &agent.CompactionSettings{Auto: true}
}

func TestCeiling(t *testing.T) {
	def := agent.DefaultCompaction
	for _, c := range []struct {
		name   string
		s      agent.CompactionSettings
		window int
		want   float64
	}{
		{"share above min", def, 200_000, 170_000},
		{"min on 32k", def, 32_000, 16_000},
		{"min on 100k", def, 100_000, 84_000},
		{"share below 32k", def, 31_999, 31_999 - 4_799},
		{"tiny window", def, 100, 85},
		{"tokens", agent.CompactionSettings{Reserve: &agent.Reserve{Tokens: 8_000}}, 100_000, 92_000},
		{"percent", agent.CompactionSettings{Reserve: &agent.Reserve{Percent: 10}}, 128_000, 115_200},
		{"percent floored", agent.CompactionSettings{Reserve: &agent.Reserve{Percent: 33.3}}, 1_000, 667},
		{"reserve not below window", agent.CompactionSettings{Reserve: &agent.Reserve{Tokens: 200_000}}, 200_000, 170_000},
		{"zero reserve", agent.CompactionSettings{Reserve: &agent.Reserve{}}, 50_000, 50_000},
	} {
		if got := c.s.Ceiling(c.window); got != c.want {
			t.Errorf("%s: Ceiling(%d) = %v, want %v", c.name, c.window, got, c.want)
		}
	}
	if got := def.Ceiling(0); !math.IsInf(got, 1) {
		t.Fatalf("unknown window: %v", got)
	}
	if got := def.Cap(0); got != 170_000 {
		t.Fatalf("cap of unknown window = %d", got)
	}
	if got := def.Cap(32_000); got != 16_000 {
		t.Fatalf("cap = %d", got)
	}
	if def.KeepTokens != 15_000 || !def.Auto || def.Precompute || def.Reserve != nil {
		t.Fatalf("defaults: %+v", def)
	}
}

func TestUnknownWindowNeverCompactsAutomatically(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: strings.Repeat("a", 4000)}, provider.Finish{Reason: provider.FinishStop, InputTokens: 1_000_000}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}}},
	)
	r, _, _, _ := setup(t, p, keepNone)
	in := prompt()
	for _, text := range []string{"first", "second"} {
		in.Text = text
		if _, err := r.Start(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		if err := r.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(p.Requests()); n != 2 {
		t.Fatalf("requests = %d, want 2 (no summary request)", n)
	}
}

func TestCompactionKeepsTailVerbatim(t *testing.T) {
	// Replies of 400 bytes estimate 100 tokens each; a tail of 150 tokens
	// keeps the second exchange and the latest prompt.
	reply := func(s string) fake.Turn {
		return fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: strings.Repeat(s, 400)}, provider.Finish{Reason: provider.FinishStop, InputTokens: 10}}}
	}
	p := fake.New(
		reply("a"), reply("b"),
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}, provider.Finish{Reason: provider.FinishStop, InputTokens: 900}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "SUMMARY"}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
	)
	r, _, _, _ := setup(t, p, func(d *agent.Deps) {
		d.Compaction = &agent.CompactionSettings{Auto: true, KeepTokens: 150}
	})
	in := prompt()
	in.ContextLimit = 1000 // Ceiling 850
	for _, text := range []string{"one", "two", "three", "four"} {
		in.Text = text
		if _, err := r.Start(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		if err := r.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	reqs := p.Requests()
	if len(reqs) != 5 {
		t.Fatalf("requests = %d", len(reqs))
	}
	// The summary request covers the first exchange and the start of the second
	// only up to the tail; the last request is summary + tail.
	last := reqs[4].Messages
	var texts []string
	for _, m := range last {
		texts = append(texts, m.Text)
	}
	if len(last) < 2 || !strings.Contains(last[0].Text, "SUMMARY") || last[len(last)-1].Text != "four" {
		t.Fatalf("request after compaction: %q", texts)
	}
	if strings.Contains(strings.Join(texts, "|"), strings.Repeat("a", 400)) {
		t.Fatalf("summarised text still sent: %q", texts)
	}
	if !strings.Contains(strings.Join(texts, "|"), "answer") || !strings.Contains(strings.Join(texts, "|"), "three") {
		t.Fatalf("tail not kept: %q", texts)
	}
}

func TestCompactionSummarisesBeforeLatestUser(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: strings.Repeat("a", 400)}, provider.Finish{Reason: provider.FinishStop, InputTokens: 50}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "SUMMARY"}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}}},
	)
	r, st, _, sid := setup(t, p, keepNone)
	in := prompt()
	in.ContextLimit, in.OutputLimit = 100, 10
	for _, text := range []string{"first", "second"} {
		in.Text = text
		if _, err := r.Start(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		if err := r.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d", len(reqs))
	}
	last := reqs[2].Messages
	if len(last) != 2 || !strings.Contains(last[0].Text, "SUMMARY") || last[1].Text != "second" {
		t.Fatalf("request after compaction: %+v", last)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	n := 0
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type == session.PartCompaction {
				n++
			}
		}
	}
	if n != 1 {
		t.Fatalf("compaction parts = %d", n)
	}
}

// compactionEvent is the payload of a compaction.* event.
type compactionEvent struct {
	Type      string
	Reason    string `json:"reason"`
	InboxID   string `json:"inbox_id"`
	MessageID string `json:"message_id"`
	Error     *struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	} `json:"error"`
}

func compactionEvents(t *testing.T, bus *event.Bus) []compactionEvent {
	t.Helper()
	var out []compactionEvent
	for _, e := range bus.Snapshot() {
		switch e.Type {
		case event.TypeCompactionStarted, event.TypeCompactionEnded, event.TypeCompactionFailed:
			var c compactionEvent
			if err := json.Unmarshal(e.Data, &c); err != nil {
				t.Fatal(err)
			}
			c.Type = e.Type
			out = append(out, c)
		}
	}
	return out
}

func eventTypes(evs []compactionEvent) string {
	var s []string
	for _, e := range evs {
		s = append(s, e.Type+":"+e.Reason)
	}
	return strings.Join(s, ",")
}

// lastAssistant returns the last assistant message of the session.
func lastAssistant(t *testing.T, st *session.Store, sid string) session.Message {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Message.Role == session.RoleAssistant {
			return msgs[i].Message
		}
	}
	t.Fatal("no assistant message")
	return session.Message{}
}

func errKind(m session.Message) string {
	var e struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(m.Error, &e)
	return e.Kind
}

// runPrompts sends each text as a prompt and waits for its turn.
func runPrompts(t *testing.T, r *agent.Runner, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if _, err := r.Start(context.Background(), ask(text)); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, r)
	}
}

func TestOverflowCompactsOnceAndRedoesStep(t *testing.T) {
	p := fake.New(say("one"), fake.Overflow(), say("SUMMARY"), say("done"))
	r, st, bus, sid := setup(t, p, keepNone)
	runPrompts(t, r, "first", "second")
	reqs := p.Requests()
	if len(reqs) != 4 {
		t.Fatalf("requests = %d, want answer, overflow, summary, redo", len(reqs))
	}
	if got := strings.Join(userTexts(reqs[3]), "|"); !strings.Contains(got, "SUMMARY") || !strings.HasSuffix(got, "second") || strings.Contains(got, "first") {
		t.Fatalf("redo request users = %q", got)
	}
	if m := lastAssistant(t, st, sid); m.Outcome != session.OutcomeCompleted {
		t.Fatalf("last step = %+v", m)
	}
	evs := compactionEvents(t, bus)
	if eventTypes(evs) != "compaction.started:auto,compaction.ended:auto" || evs[1].MessageID == "" {
		t.Fatalf("events = %+v", evs)
	}
	// The rejected attempt is stored failed without the overflow error.
	msgs, _ := st.Messages(context.Background(), sid)
	for _, m := range msgs {
		if len(m.Message.Error) > 0 {
			t.Fatalf("stored error on %s: %s", m.Message.ID, m.Message.Error)
		}
	}
}

func TestSecondOverflowFailsTurn(t *testing.T) {
	p := fake.New(say("one"), fake.Overflow(), say("SUMMARY"), fake.Overflow())
	r, st, bus, sid := setup(t, p, keepNone)
	runPrompts(t, r, "first", "second")
	if n := len(p.Requests()); n != 4 {
		t.Fatalf("requests = %d, want one overflow compaction only", n)
	}
	m := lastAssistant(t, st, sid)
	if m.Outcome != session.OutcomeFailed || errKind(m) != string(provider.KindContextOverflow) {
		t.Fatalf("last step = %+v %s", m, m.Error)
	}
	if got := eventTypes(compactionEvents(t, bus)); got != "compaction.started:auto,compaction.ended:auto" {
		t.Fatalf("events = %s", got)
	}
}

func TestOverflowWithAutoOffFails(t *testing.T) {
	p := fake.New(say("one"), fake.Overflow(), say("SUMMARY"))
	r, st, bus, sid := setup(t, p, func(d *agent.Deps) { d.Compaction = &agent.CompactionSettings{} })
	runPrompts(t, r, "first", "second")
	if n := len(p.Requests()); n != 2 {
		t.Fatalf("requests = %d, want no summary request", n)
	}
	if m := lastAssistant(t, st, sid); errKind(m) != string(provider.KindContextOverflow) {
		t.Fatalf("last step = %+v", m)
	}
	if evs := compactionEvents(t, bus); len(evs) != 0 {
		t.Fatalf("events = %+v", evs)
	}
}

func TestOverflowWithNothingToCompactFails(t *testing.T) {
	p := fake.New(fake.Overflow())
	r, st, bus, sid := setup(t, p, keepNone)
	runPrompts(t, r, "first")
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d", n)
	}
	if m := lastAssistant(t, st, sid); m.Outcome != session.OutcomeFailed || errKind(m) != string(provider.KindContextOverflow) {
		t.Fatalf("last step = %+v %s", m, m.Error)
	}
	if got := eventTypes(compactionEvents(t, bus)); got != "compaction.failed:auto" {
		t.Fatalf("events = %s", got)
	}
}

// requestSize counts the text bytes of the conversation of a summary
// request: every message but the closing ask.
func requestSize(req provider.Request) int {
	n := 0
	for _, m := range req.Messages[:len(req.Messages)-1] {
		n += len(m.Text)
	}
	return n
}

func TestRejectedSummaryShrinksThenFails(t *testing.T) {
	ctx := context.Background()
	o := fake.Overflow()
	p := fake.New(say(strings.Repeat("a", 4000)), o, o, o, o, o, say("never"))
	r, st, bus, sid := setup(t, p, keepNone)
	runPrompts(t, r, "first")
	if _, err := r.Compact(ctx, ask(""), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()[1:]
	if len(reqs) != 5 {
		t.Fatalf("summary requests = %d, want 1 + 4 shrinks", len(reqs))
	}
	first := requestSize(reqs[0]) / 4
	for k, share := range agent.ShrinkSteps {
		got := requestSize(reqs[k+1]) / 4
		if got > int(float64(first)*share) || got >= requestSize(reqs[k])/4 {
			t.Fatalf("attempt %d: %d tokens, first rejected %d, share %v", k+1, got, first, share)
		}
	}
	evs := compactionEvents(t, bus)
	if eventTypes(evs) != "compaction.started:manual,compaction.failed:manual" || evs[1].Error == nil || evs[1].Error.Kind != string(provider.KindContextOverflow) {
		t.Fatalf("events = %+v", evs)
	}
	msgs, _ := st.Messages(ctx, sid)
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type == session.PartCompaction {
				t.Fatal("a failed compaction stored a summary")
			}
		}
	}
}

func TestRejectedSummarySucceedsAfterShrink(t *testing.T) {
	o := fake.Overflow()
	p := fake.New(say(strings.Repeat("a", 4000)), o, say("SUMMARY"), say("after"))
	r, _, bus, _ := setup(t, p, keepNone)
	runPrompts(t, r, "first")
	if _, err := r.Compact(context.Background(), ask(""), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	runPrompts(t, r, "next")
	reqs := p.Requests()
	if len(reqs) != 4 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if !strings.Contains(reqs[2].Messages[len(reqs[2].Messages)-2].Text, strings.Repeat("a", 100)) {
		t.Fatalf("shrunk request lost the transcript: %+v", reqs[2].Messages)
	}
	if got := strings.Join(userTexts(reqs[3]), "|"); !strings.Contains(got, "SUMMARY") || strings.Contains(got, "first") {
		t.Fatalf("request after compaction = %q", got)
	}
	if got := eventTypes(compactionEvents(t, bus)); got != "compaction.started:manual,compaction.ended:manual" {
		t.Fatalf("events = %s", got)
	}
}

func TestManualCompactionWhenIdleRunsAlone(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("one"), say("SUMMARY"), say("two"))
	r, st, bus, _ := setup(t, p, keepNone)
	runPrompts(t, r, "first")
	sub, err := r.Compact(ctx, ask(""), "")
	if err != nil || sub.InboxID == "" || sub.TurnID == "" {
		t.Fatalf("compact = %+v, %v", sub, err)
	}
	waitIdle(t, r)
	if n := len(p.Requests()); n != 2 {
		t.Fatalf("requests = %d, want no model step after the summary", n)
	}
	evs := compactionEvents(t, bus)
	if eventTypes(evs) != "compaction.started:manual,compaction.ended:manual" || evs[0].InboxID != sub.InboxID {
		t.Fatalf("events = %+v", evs)
	}
	if it, _ := st.GetInbox(ctx, sub.InboxID); it.Status != session.InboxDelivered || it.Kind != session.InboxCompact {
		t.Fatalf("item = %+v", it)
	}
	runPrompts(t, r, "next")
	if got := strings.Join(userTexts(p.Requests()[2]), "|"); !strings.Contains(got, "SUMMARY") || strings.Contains(got, "first") || !strings.HasSuffix(got, "next") {
		t.Fatalf("request after compaction = %q", got)
	}
}

func TestSteerCompactionRunsAtStepBoundary(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), say("SUMMARY"), say("done"))
	g := newGate()
	r, _, bus, _ := setup(t, p, keepNone, func(d *agent.Deps) { d.Tools = g })
	if _, err := r.Submit(ctx, ask("first"), ""); err != nil {
		t.Fatal(err)
	}
	<-g.started
	sub, err := r.Compact(ctx, ask(""), session.DeliverySteer)
	if err != nil || sub.TurnID != "" {
		t.Fatalf("compact = %+v, %v", sub, err)
	}
	close(g.release)
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if got := strings.Join(userTexts(reqs[2]), "|"); !strings.Contains(got, "SUMMARY") || strings.Contains(got, "first") {
		t.Fatalf("step after compaction = %q", got)
	}
	if got := eventTypes(compactionEvents(t, bus)); got != "compaction.started:manual,compaction.ended:manual" {
		t.Fatalf("events = %s", got)
	}
	if n := count(bus, event.TypeSessionIdle); n != 1 {
		t.Fatalf("session.idle = %d, want one turn", n)
	}
}

func TestCompactCommitsStagedRevert(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("one"))
	r, st, bus, sid := setup(t, p, keepNone)
	info, err := r.Start(ctx, ask("first"))
	if err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if _, err := (&agent.Reverter{Store: st}).Revert(ctx, sid, info.MessageID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Compact(ctx, ask(""), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if s, _ := st.GetSession(ctx, sid); s.Revert != nil {
		t.Fatalf("revert still staged: %+v", s.Revert)
	}
	if texts, _ := storedUsers(t, st, sid); len(texts) != 1 || texts[0] != "" {
		t.Fatalf("user messages = %q, want only the compact request", texts)
	}
	// Nothing is left to summarise.
	if got := eventTypes(compactionEvents(t, bus)); got != "compaction.failed:manual" {
		t.Fatalf("events = %s", got)
	}
}
