package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestThreshold(t *testing.T) {
	cs := agent.CompactionSettings{Auto: true}
	if got := cs.Threshold(100000, 0); got != 80000 {
		t.Fatalf("default reserve: %d", got)
	}
	if got := cs.Threshold(100000, 8000); got != 92000 {
		t.Fatalf("reserve capped by output limit: %d", got)
	}
	if got := cs.Threshold(0, 0); got != 0 {
		t.Fatalf("unknown limit: %d", got)
	}
}

func TestCompactionSummarisesBeforeLatestUser(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: strings.Repeat("a", 400)}, provider.Finish{Reason: provider.FinishStop, InputTokens: 50}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "SUMMARY"}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "answer"}}},
	)
	r, st, _, sid := setup(t, p)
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
