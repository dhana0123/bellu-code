package agent_test

import (
	"context"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Feature: bellu-code-clean-rebuild, Property 21: Compaction keeps the latest prompt
//
// **Validates: Requirements 9.6**
func TestProperty21CompactionKeepsLatestPrompt(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		contextLimit := rapid.IntRange(200, 5000).Draw(t, "contextLimit")
		outputLimit := rapid.IntRange(10, 100).Draw(t, "outputLimit")
		// Small windows keep 15% free; ReserveMin applies from 32,000 up.
		threshold := contextLimit - contextLimit*15/100
		earlier := rapid.IntRange(0, 3).Draw(t, "earlierTurns")
		// The previous request reported more input tokens than fit.
		over := threshold + rapid.IntRange(1, 1000).Draw(t, "over")
		word := rapid.StringMatching(`[a-z]{1,12}`)
		summary := "SUM-" + word.Draw(t, "summary")
		latest := "LATEST-" + word.Draw(t, "latest")

		// Earlier turns are small and report few tokens, so only the last
		// of them pushes the history over the limit.
		var script []fake.Turn
		for i := 0; i < earlier; i++ {
			script = append(script, fake.Turn{Parts: []provider.Part{
				provider.TextDelta{Text: "r" + word.Draw(t, "reply")},
				provider.Finish{Reason: provider.FinishStop, InputTokens: 1},
			}})
		}
		script = append(script,
			fake.Turn{Parts: []provider.Part{
				provider.TextDelta{Text: "big"},
				provider.Finish{Reason: provider.FinishStop, InputTokens: over},
			}},
			fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: summary}}},
			fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}}},
		)
		p := fake.New(script...)
		r, st, _, sid := setup(tt, p, keepNone)

		in := prompt()
		in.ContextLimit, in.OutputLimit = contextLimit, outputLimit
		texts := make([]string, 0, earlier+2)
		for i := 0; i < earlier+1; i++ {
			texts = append(texts, "earlier-"+word.Draw(t, "earlierText"))
		}
		texts = append(texts, latest)
		for _, text := range texts {
			in.Text = text
			if _, err := r.Start(context.Background(), in); err != nil {
				t.Fatal(err)
			}
			if err := r.Wait(context.Background()); err != nil {
				t.Fatal(err)
			}
		}

		reqs := p.Requests()
		if len(reqs) != earlier+3 {
			t.Fatalf("requests = %d, want %d", len(reqs), earlier+3)
		}
		msgs := reqs[len(reqs)-1].Messages
		if len(msgs) != 2 {
			t.Fatalf("final request has %d messages: %+v", len(msgs), msgs)
		}
		if !strings.Contains(msgs[0].Text, summary) {
			t.Fatalf("no summary in first message: %q", msgs[0].Text)
		}
		if msgs[1].Role != provider.RoleUser || msgs[1].Text != latest {
			t.Fatalf("latest prompt changed: %+v", msgs[1])
		}
		size := 0
		for _, m := range msgs {
			size += len(m.Text)
		}
		if size/4 > contextLimit {
			t.Fatalf("estimated size %d exceeds limit %d", size/4, contextLimit)
		}

		stored, err := st.Messages(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, m := range stored {
			for _, part := range m.Parts {
				if part.Type == session.PartCompaction {
					n++
				}
			}
		}
		if n != 1 {
			t.Fatalf("compaction entries = %d, want 1", n)
		}
	})
}

// Feature: bellu-agent-parity, Property 22: The tail is kept verbatim
//
// **Validates: Requirements 14.2**
func TestParityProperty22TailKeptVerbatim(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		exchanges := rapid.IntRange(1, 4).Draw(t, "exchanges")
		keep := rapid.IntRange(50, 600).Draw(t, "keepTokens")
		var script []fake.Turn
		for i := 0; i < exchanges; i++ {
			size := rapid.IntRange(40, 800).Draw(t, "replyBytes")
			script = append(script, fake.Turn{Parts: []provider.Part{
				provider.TextDelta{Text: strings.Repeat(string(rune('a'+i)), size)},
				provider.Finish{Reason: provider.FinishStop, InputTokens: 10},
			}})
		}
		// The last exchange reports more input than the Ceiling (850).
		script = append(script,
			fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}, provider.Finish{Reason: provider.FinishStop, InputTokens: 900}}},
			fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "SUMMARY"}}},
			fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
		)
		p := fake.New(script...)
		r, _, _, _ := setup(tt, p, func(d *agent.Deps) {
			d.Compaction = &agent.CompactionSettings{Auto: true, KeepTokens: keep}
		})
		in := prompt()
		in.ContextLimit = 1000
		for i := 0; i <= exchanges+1; i++ {
			in.Text = "prompt-" + string(rune('A'+i))
			if _, err := r.Start(context.Background(), in); err != nil {
				t.Fatal(err)
			}
			if err := r.Wait(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		reqs := p.Requests()
		compacted := len(reqs) == exchanges+3
		if !compacted && len(reqs) != exchanges+2 {
			t.Fatalf("requests = %d, want %d or %d", len(reqs), exchanges+2, exchanges+3)
		}
		// Everything the history held before the compaction, in order.
		before := append([]provider.Message(nil), reqs[exchanges].Messages...)
		before = append(before, provider.Message{Role: provider.RoleAssistant, Text: "answer"})
		latest := "prompt-" + string(rune('A'+exchanges+1))
		before = append(before, provider.Message{Role: provider.RoleUser, Text: latest})
		final := reqs[len(reqs)-1].Messages
		if !compacted {
			// The whole history fits the keep budget: it is sent as is.
			if len(final) != len(before) {
				t.Fatalf("uncompacted request has %d messages, want %d", len(final), len(before))
			}
			for i := range final {
				if final[i].Role != before[i].Role || final[i].Text != before[i].Text {
					t.Fatalf("message %d = %+v, want %+v", i, final[i], before[i])
				}
			}
			return
		}
		if len(final) < 2 || !strings.Contains(final[0].Text, "SUMMARY") {
			t.Fatalf("final request does not start with the summary: %+v", final)
		}
		tail := final[1:]
		if len(tail) > len(before) {
			t.Fatalf("tail longer than the history: %d > %d", len(tail), len(before))
		}
		suffix := before[len(before)-len(tail):]
		for i := range tail {
			if tail[i].Role != suffix[i].Role || tail[i].Text != suffix[i].Text {
				t.Fatalf("tail message %d = %+v, want %+v", i, tail[i], suffix[i])
			}
		}
		if last := tail[len(tail)-1]; last.Role != provider.RoleUser || last.Text != latest {
			t.Fatalf("latest prompt not last: %+v", last)
		}
	})
}

// Feature: bellu-agent-parity, Property 23: Overflow recovery is bounded
//
// **Validates: Requirements 14.3**
func TestParityProperty23OverflowRecoveryBounded(t *testing.T) {
	tt := t
	rapid.Check(t, func(t *rapid.T) {
		if rapid.Bool().Draw(t, "stepOverflow") {
			auto := rapid.Bool().Draw(t, "auto")
			o := fake.Overflow()
			p := fake.New(say("one"), o, say("SUMMARY"), o, o, o)
			r, st, _, sid := setup(tt, p, func(d *agent.Deps) { d.Compaction = &agent.CompactionSettings{Auto: auto} })
			runPrompts(tt, r, "first", "second")
			want := 2
			if auto {
				want = 4 // answer, overflow, one summary, redo
			}
			if n := len(p.Requests()); n != want {
				t.Fatalf("auto %v: requests = %d, want %d", auto, n, want)
			}
			if m := lastAssistant(tt, st, sid); errKind(m) != string(provider.KindContextOverflow) {
				t.Fatalf("last step = %+v", m)
			}
			return
		}
		k := rapid.IntRange(0, 7).Draw(t, "summaryRejections")
		script := []fake.Turn{say(strings.Repeat("a", 4000))}
		for i := 0; i < k; i++ {
			script = append(script, fake.Overflow())
		}
		script = append(script, say("SUMMARY"))
		p := fake.New(script...)
		r, _, _, _ := setup(tt, p, keepNone)
		runPrompts(tt, r, "first")
		if _, err := r.Compact(context.Background(), ask(""), ""); err != nil {
			t.Fatal(err)
		}
		waitIdle(tt, r)
		reqs := p.Requests()[1:]
		if want := min(k, 4) + 1; len(reqs) != want {
			t.Fatalf("k=%d: summary requests = %d, want %d", k, len(reqs), want)
		}
		first := requestSize(reqs[0]) / 4
		for i := 1; i < len(reqs); i++ {
			got := requestSize(reqs[i]) / 4
			if got > int(float64(first)*agent.ShrinkSteps[i-1]) || got >= requestSize(reqs[i-1])/4 {
				t.Fatalf("attempt %d: %d tokens, first %d", i, got, first)
			}
		}
	})
}
