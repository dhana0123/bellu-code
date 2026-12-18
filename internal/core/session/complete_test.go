package session

import (
	"context"
	"math"
	"testing"

	"pgregory.net/rapid"
)

func ptr[T any](v T) *T { return &v }

func near(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

func TestMessageCost(t *testing.T) {
	sonnet := Prices{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	cases := []struct {
		name                 string
		p                    Prices
		in, out, read, write int64
		want                 float64
	}{
		{"no cache", sonnet, 1_000_000, 1_000_000, 0, 0, 18},
		{"cache prices", sonnet, 1_000_000, 0, 600_000, 200_000, (200_000*3 + 600_000*0.3 + 200_000*3.75) / 1e6},
		{"unknown cache write uses input", Prices{Input: 1.25, Output: 10, CacheRead: 0.125}, 1000, 100, 400, 100,
			(500*1.25 + 400*0.125 + 100*1.25 + 100*10) / 1e6},
		{"unknown cache read uses input", Prices{Input: 2, Output: 4}, 1000, 0, 1000, 0, 1000 * 2 / 1e6},
		{"cache above input is cut", sonnet, 10, 0, 50, 50, 10 * 0.3 / 1e6},
		{"zero", sonnet, 0, 0, 0, 0, 0},
	}
	for _, c := range cases {
		if got := MessageCost(c.p, c.in, c.out, c.read, c.write); !near(got, c.want) {
			t.Errorf("%s: cost = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCompleteMessageRecordsUsageAndAddsToSession(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newTestStore(t)
	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(c Completion) string {
		t.Helper()
		m := Message{ID: NewMessageID(), SessionID: ses.ID, Role: RoleAssistant}
		if err := s.AppendMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := s.CompleteMessage(ctx, m.ID, c); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	first := add(Completion{Outcome: OutcomeCompleted, TokensInput: ptr[int64](100), TokensOutput: ptr[int64](10),
		TokensCacheRead: ptr[int64](60), TokensCacheWrite: ptr[int64](20), Cost: ptr(0.5)})
	add(Completion{Outcome: OutcomeFailed, TokensInput: ptr[int64](50), TokensOutput: ptr[int64](5),
		TokensCacheRead: ptr[int64](40), Cost: ptr(0.25)})
	// No usage at all adds nothing.
	add(Completion{Outcome: OutcomeAborted})

	got, err := s.GetSession(ctx, ses.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TokensInput != 150 || got.TokensOutput != 15 || got.TokensCacheRead != 100 || got.TokensCacheWrite != 20 || !near(got.Cost, 0.75) {
		t.Fatalf("session totals = %+v", got)
	}
	msgs, err := s.Messages(ctx, ses.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := msgs[0].Message
	if m.ID != first || *m.TokensCacheRead != 60 || *m.TokensCacheWrite != 20 || *m.Cost != 0.5 {
		t.Fatalf("message = %+v", m)
	}
	if msgs[2].Message.Cost != nil || msgs[2].Message.TokensCacheRead != nil {
		t.Fatalf("empty completion stored usage: %+v", msgs[2].Message)
	}

	// Completing a message again replaces its values; the session gets the
	// difference only.
	if err := s.CompleteMessage(ctx, first, Completion{Outcome: OutcomeCompleted, TokensInput: ptr[int64](120),
		TokensOutput: ptr[int64](10), TokensCacheRead: ptr[int64](60), TokensCacheWrite: ptr[int64](20), Cost: ptr(0.6)}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSession(ctx, ses.ID)
	if got.TokensInput != 170 || !near(got.Cost, 0.85) {
		t.Fatalf("totals after second completion = %+v", got)
	}
}

// Feature: bellu-agent-parity, Property 30: Cost formula
//
// **Validates: Requirements 18.4, 18.5**
//
// For any token counts with cacheRead + cacheWrite ≤ input and any prices,
// the message cost equals the formula, and the session totals equal the sums
// over its messages.
func TestPropertyCostFormula(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newTestStore(t)
	rapid.Check(t, func(rt *rapid.T) {
		ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
		if err != nil {
			rt.Fatal(err)
		}
		price := func(label string, unknown bool) float64 {
			if unknown && rapid.Bool().Draw(rt, label+"Unknown") {
				return 0
			}
			return rapid.Float64Range(0.01, 100).Draw(rt, label)
		}
		p := Prices{Input: price("in", false), Output: price("out", false), CacheRead: price("cr", true), CacheWrite: price("cw", true)}
		cr, cw := p.CacheRead, p.CacheWrite
		if cr == 0 {
			cr = p.Input
		}
		if cw == 0 {
			cw = p.Input
		}
		var sumIn, sumOut, sumRead, sumWrite int64
		var sumCost float64
		n := rapid.IntRange(1, 5).Draw(rt, "messages")
		for i := 0; i < n; i++ {
			in := rapid.Int64Range(0, 2_000_000).Draw(rt, "input")
			read := rapid.Int64Range(0, in).Draw(rt, "read")
			write := rapid.Int64Range(0, in-read).Draw(rt, "write")
			out := rapid.Int64Range(0, 200_000).Draw(rt, "output")
			cost := MessageCost(p, in, out, read, write)
			want := (float64(in-read-write)*p.Input + float64(read)*cr + float64(write)*cw + float64(out)*p.Output) / 1e6
			if !near(cost, want) {
				rt.Fatalf("cost = %v, want %v", cost, want)
			}
			m := Message{ID: NewMessageID(), SessionID: ses.ID, Role: RoleAssistant}
			if err := s.AppendMessage(ctx, m); err != nil {
				rt.Fatal(err)
			}
			if err := s.CompleteMessage(ctx, m.ID, Completion{Outcome: OutcomeCompleted, TokensInput: &in, TokensOutput: &out,
				TokensCacheRead: &read, TokensCacheWrite: &write, Cost: &cost}); err != nil {
				rt.Fatal(err)
			}
			sumIn, sumOut, sumRead, sumWrite, sumCost = sumIn+in, sumOut+out, sumRead+read, sumWrite+write, sumCost+cost
		}
		got, err := s.GetSession(ctx, ses.ID)
		if err != nil {
			rt.Fatal(err)
		}
		if got.TokensInput != sumIn || got.TokensOutput != sumOut || got.TokensCacheRead != sumRead ||
			got.TokensCacheWrite != sumWrite || !near(got.Cost, sumCost) {
			rt.Fatalf("totals = %+v, want in=%d out=%d read=%d write=%d cost=%v", got, sumIn, sumOut, sumRead, sumWrite, sumCost)
		}
	})
}
