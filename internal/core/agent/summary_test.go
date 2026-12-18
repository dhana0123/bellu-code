package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

func TestSummarizeSendsTranscriptAndReturnsAnswer(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("Fixed the login redirect in auth/handler.go."))
	r, st, _, sid := setup(t, p)
	if _, err := agent.Summarize(ctx, st, p, sid, "fake/m"); !errors.Is(err, agent.ErrNothingToSummarize) {
		t.Fatalf("empty session: %v", err)
	}
	runPrompt(t, r, ask("the login page loops"))
	sp := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "  Fixed the redirect loop.  "}}})
	got, err := agent.Summarize(ctx, st, sp, sid, "fake/small")
	if err != nil || got != "Fixed the redirect loop." {
		t.Fatalf("summary = %q %v", got, err)
	}
	req := sp.Requests()[0]
	if req.Model != "fake/small" || len(req.Tools) != 0 || len(req.System) != 1 {
		t.Fatalf("request = %+v", req)
	}
	text := req.Messages[0].Text
	if !strings.Contains(text, "User: the login page loops") || !strings.Contains(text, "Assistant: Fixed the login redirect") {
		t.Fatalf("transcript = %q", text)
	}
}

func TestTranscriptKeepsTheEnd(t *testing.T) {
	ctx := context.Background()
	turns := []fake.Turn{}
	for i := 0; i < 40; i++ {
		turns = append(turns, say(strings.Repeat("word ", 400)))
	}
	p := fake.New(turns...)
	r, st, _, sid := setup(t, p)
	for i := 0; i < 40; i++ {
		runPrompt(t, r, ask("next"))
	}
	msgs, _ := st.Messages(ctx, sid)
	tr := agent.Transcript(msgs)
	if len(tr) > agent.SummaryMaxInput+64 || !strings.HasPrefix(tr, "(earlier messages left out)") || !strings.HasSuffix(strings.TrimSpace(tr), "word") {
		t.Fatalf("transcript len %d, start %q", len(tr), tr[:40])
	}
}
