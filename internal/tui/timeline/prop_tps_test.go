package timeline

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func drawSteps(t *rapid.T) []Step {
	n := rapid.IntRange(0, 6).Draw(t, "n")
	steps := make([]Step, n)
	for i := range steps {
		created := int64(rapid.IntRange(0, 100000).Draw(t, "created"))
		dur := int64(rapid.SampledFrom([]int{0, 1, 500, 1000, 7777, 120000}).Draw(t, "dur"))
		steps[i] = Step{
			Tokens:    int64(rapid.SampledFrom([]int{0, 1, 10, 333, 5000}).Draw(t, "tokens")),
			Created:   created,
			Completed: created + dur + 1, // a finished message always has a completion time
		}
	}
	return steps
}

// Feature: bellu-code-tui, Property 89: Tokens per second is the token sum over the time sum
// **Validates: Requirements 22.24, 22.25**
func TestPropTokensPerSecondIsSumOverSum(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		steps := drawSteps(t)
		var tokens, ms int64
		for _, s := range steps {
			tokens += s.Tokens
			ms += s.Completed - s.Created
		}
		got, ok := TokensPerSecond(steps)
		if wantOK := tokens > 0 && ms > 0; ok != wantOK {
			t.Fatalf("ok = %v with %d tokens over %d ms", ok, tokens, ms)
		}
		if !ok {
			return
		}
		if got < 0 {
			t.Fatalf("negative speed %v", got)
		}
		want := float64(tokens) / (float64(ms) / 1000)
		if math.Abs(got-want) > 1e-9*want {
			t.Fatalf("speed %v, want %v", got, want)
		}
		// Scaling every duration by k divides the speed by k.
		k := int64(rapid.IntRange(2, 9).Draw(t, "k"))
		scaled := make([]Step, len(steps))
		for i, s := range steps {
			scaled[i] = Step{Tokens: s.Tokens, Created: s.Created, Completed: s.Created + (s.Completed-s.Created)*k}
		}
		y, ok2 := TokensPerSecond(scaled)
		if !ok2 || math.Abs(got/float64(k)-y) > 1e-9*got {
			t.Fatalf("scaled by %d: %v, want %v", k, y, got/float64(k))
		}
	})
}

// Feature: bellu-code-tui, Property 89: the Turn_Footer speed counts output and reasoning tokens
// **Validates: Requirements 22.24, 22.25**
func TestPropTurnSpeedSumsOutputAndReasoningTokens(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "messages")
		msgs := []*store.MessageState{{Meta: wire.Message{ID: "u", Role: "user", TurnID: "t", TimeCreated: 1}}}
		var tokens, ms int64
		for i := 0; i < n; i++ {
			out := int64(rapid.IntRange(0, 4000).Draw(t, "out"))
			reas := int64(rapid.IntRange(0, 4000).Draw(t, "reasoning"))
			in := int64(rapid.IntRange(0, 9000).Draw(t, "input"))
			created := int64(10 + i*100000)
			dur := int64(rapid.IntRange(1, 90000).Draw(t, "dur"))
			msgs = append(msgs, &store.MessageState{Meta: wire.Message{
				ID: "a" + string(rune('0'+i)), Role: "assistant", TurnID: "t", Agent: "build", ModelID: "m",
				TokensInput: in, TokensOutput: out, TokensReasoning: reas,
				TimeCreated: created, TimeCompleted: created + dur,
			}})
			tokens += out + reas
			ms += dur
		}
		info, ok := TurnInfos(msgs, nil)[msgs[len(msgs)-1].Meta.ID]
		if !ok {
			t.Fatal("finished turn has no footer data")
		}
		if info.HasTPS != (tokens > 0 && ms > 0) {
			t.Fatalf("HasTPS = %v with %d tokens over %d ms", info.HasTPS, tokens, ms)
		}
		if info.HasTPS {
			want := float64(tokens) / (float64(ms) / 1000)
			if info.TPS < 0 || math.Abs(info.TPS-want) > 1e-9*want {
				t.Fatalf("turn speed %v, want %v", info.TPS, want)
			}
		}
	})
}
