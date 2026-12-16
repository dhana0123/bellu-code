package agent_test

import (
	"context"
	"strings"
	"testing"

	"pgregory.net/rapid"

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
		threshold := contextLimit - outputLimit // reserve is capped by the output limit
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
		r, st, _, sid := setup(tt, p)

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
