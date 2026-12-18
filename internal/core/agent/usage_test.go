package agent_test

import (
	"context"
	"math"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestStepRecordsCacheUsageAndCost(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.Usage{InputTokens: 1, OutputTokens: 1},
			provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 1000, OutputTokens: 100, CacheReadTokens: 600, CacheWriteTokens: 300},
		}},
		// No Finish counts: the latest Usage part is used.
		fake.Turn{Parts: []provider.Part{
			provider.TextDelta{Text: "done"},
			provider.Usage{InputTokens: 2000, OutputTokens: 50, CacheReadTokens: 1500},
		}},
	)
	r, st, _, sid := setup(t, p)
	prices := session.Prices{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	in := prompt()
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "fake/m", Prices: &prices}, nil
	}
	ctx := context.Background()
	if _, err := r.Start(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs, err := st.Messages(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("messages = %d", len(msgs))
	}
	want := []struct {
		in, out, read, write int64
		cost                 float64
	}{
		{1000, 100, 600, 300, (100*3 + 600*0.3 + 300*3.75 + 100*15) / 1e6},
		{2000, 50, 1500, 0, (500*3 + 1500*0.3 + 50*15) / 1e6},
	}
	var sumCost float64
	for i, w := range want {
		m := msgs[i+1].Message
		if m.TokensInput == nil || *m.TokensInput != w.in || *m.TokensOutput != w.out ||
			*m.TokensCacheRead != w.read || *m.TokensCacheWrite != w.write || m.Cost == nil || math.Abs(*m.Cost-w.cost) > 1e-12 {
			t.Fatalf("message %d = %+v", i+1, m)
		}
		sumCost += w.cost
	}
	s, err := st.GetSession(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.TokensInput != 3000 || s.TokensOutput != 150 || s.TokensCacheRead != 2100 || s.TokensCacheWrite != 300 ||
		math.Abs(s.Cost-sumCost) > 1e-12 {
		t.Fatalf("session totals = %+v", s)
	}
}

func TestStepWithoutPricesRecordsNoCost(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.TextDelta{Text: "x"},
		provider.Finish{Reason: provider.FinishStop, InputTokens: 10, OutputTokens: 2, CacheReadTokens: 4},
	}})
	r, st, _, sid := setup(t, p)
	ctx := context.Background()
	if _, err := r.Start(ctx, prompt()); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.Messages(ctx, sid)
	m := msgs[1].Message
	if m.Cost != nil || m.TokensCacheRead == nil || *m.TokensCacheRead != 4 {
		t.Fatalf("message = %+v", m)
	}
	if s, _ := st.GetSession(ctx, sid); s.TokensInput != 10 || s.TokensCacheRead != 4 || s.Cost != 0 {
		t.Fatalf("session = %+v", s)
	}
}
