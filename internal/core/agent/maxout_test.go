package agent_test

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// Compaction summaries keep their own output budget, not the model limit (Req 6.8).
func TestCompactionKeepsOwnMaxOut(t *testing.T) {
	p := fake.New(say("one"), say("SUMMARY"))
	r, _, _, _ := setup(t, p, keepNone)
	runPrompts(t, r, "first")
	if _, err := r.Compact(context.Background(), ask(""), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 2 || reqs[1].MaxOut != 4096 {
		t.Fatalf("requests = %d, summary MaxOut = %d", len(reqs), reqs[len(reqs)-1].MaxOut)
	}
}

// Session summaries keep their own output budget (Req 6.8).
func TestSessionSummaryKeepsOwnMaxOut(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("done"))
	r, st, _, sid := setup(t, p)
	runPrompt(t, r, ask("hello"))
	sp := fake.New(say("summary"))
	if _, err := agent.Summarize(ctx, st, sp, sid, "fake/small"); err != nil {
		t.Fatal(err)
	}
	if got := sp.Requests()[0].MaxOut; got != 400 {
		t.Fatalf("MaxOut = %d", got)
	}
}
