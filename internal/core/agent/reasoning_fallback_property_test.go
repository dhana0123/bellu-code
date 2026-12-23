package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// sentEffort is the effort a capable model's step carries for a requested
// effort: an empty request means medium.
func sentEffort(e provider.Effort) provider.Effort {
	if e == provider.EffortNone {
		return provider.EffortMedium
	}
	return e
}

// Feature: reasoning-timeline-parity, Property 12: Reasoning fallback
//
// A turn redoes its request without reasoning exactly once iff the first
// attempt failed with invalid_request, ReasoningSent and no output. The
// fallback stores one notice (prefix + first 500 runes of the message),
// sends Reasoning "" on every later request of the turn, and a failed redo
// fails the turn with the redo's error. Otherwise the existing retry path
// runs with reasoning unchanged. The next turn sends its recorded effort.
//
// **Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5**
func TestProperty12ReasoningFallback(t *testing.T) {
	choices := []provider.Effort{provider.EffortNone, provider.EffortOff, provider.EffortLow, provider.EffortMedium, provider.EffortHigh}
	firstKinds := []provider.ErrKind{provider.KindInvalidRequest, provider.KindAuth, provider.KindUnknownModel, provider.KindRateLimit, provider.KindServer}
	redoKinds := []provider.ErrKind{provider.KindInvalidRequest, provider.KindAuth}
	rapid.Check(t, func(rt *rapid.T) {
		e1 := rapid.SampledFrom(choices).Draw(rt, "effort1")
		e2 := rapid.SampledFrom(choices).Draw(rt, "effort2")
		kind := rapid.SampledFrom(firstKinds).Draw(rt, "kind")
		sent := rapid.Bool().Draw(rt, "reasoningSent")
		output := rapid.Bool().Draw(rt, "output")
		msg := rapid.StringOfN(rapid.Rune(), 1, 700, -1).Draw(rt, "message")
		redoFails := rapid.Bool().Draw(rt, "redoFails")
		redoSent := rapid.Bool().Draw(rt, "redoReasoningSent")
		redoKind := rapid.SampledFrom(redoKinds).Draw(rt, "redoKind")
		later := rapid.IntRange(0, 3).Draw(rt, "laterSteps")

		var parts []provider.Part
		if output {
			parts = append(parts, provider.TextDelta{Text: "partial"})
		}
		turns := []fake.Turn{fake.Failed(kind, msg, sent, parts...)}
		applies := kind == provider.KindInvalidRequest && sent && !output
		retries := kind.Retryable()
		redoMsg := "redo failed " + fmt.Sprint(later)
		// The turn's outcome and request count before the second turn.
		wantFailed, wantReqs := false, 1
		switch {
		case applies && redoFails:
			turns = append(turns, fake.Failed(redoKind, redoMsg, redoSent))
			wantFailed, wantReqs = true, 2
		case applies || retries:
			for i := 0; i < later; i++ {
				turns = append(turns, toolStep())
			}
			turns = append(turns, say("done"))
			wantReqs = 1 + later + 1 // the failed attempt, later steps, the final reply
		default:
			wantFailed = true
		}
		turns = append(turns, say("next"))
		p := fake.New(turns...)

		maxRetries := 3
		r, st, _, sid := setup(t, p, func(d *agent.Deps) {
			d.MaxRetries, d.Clock, d.Random = &maxRetries, &fakeClock{}, midJitter
		})
		run := func(e provider.Effort) {
			if _, err := r.Start(context.Background(), effortPrompt(e, true)); err != nil {
				rt.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := r.Wait(ctx); err != nil {
				rt.Fatal(err)
			}
		}
		run(e1)

		got := efforts(p)
		if len(got) != wantReqs {
			rt.Fatalf("turn 1 requests = %d (%v), want %d", len(got), got, wantReqs)
		}
		if got[0] != sentEffort(e1) {
			rt.Fatalf("first request effort = %q, want %q", got[0], sentEffort(e1))
		}
		for i, e := range got[1:] {
			want := sentEffort(e1) // retry path: reasoning unchanged
			if applies {
				want = provider.EffortNone
			}
			if e != want {
				rt.Fatalf("request %d effort = %q, want %q (efforts %v)", i+1, e, want, got)
			}
		}

		notes := noticeParts(t, st, sid)
		if applies {
			text := []rune(msg)
			if len(text) > 500 {
				text = text[:500]
			}
			want := "Reasoning was turned off for this turn: " + string(text)
			if len(notes) != 1 || notes[0]["kind"] != "reasoning_off" || notes[0]["text"] != want {
				rt.Fatalf("notices = %v, want one with %q", notes, want)
			}
		} else if len(notes) != 0 {
			rt.Fatalf("notices = %v, want none", notes)
		}

		msgs, err := st.Messages(context.Background(), sid)
		if err != nil {
			rt.Fatal(err)
		}
		last := msgs[len(msgs)-1].Message
		if wantFailed {
			wantErr := msg
			if applies {
				wantErr = redoMsg
			}
			var pe provider.Error
			_ = json.Unmarshal(last.Error, &pe)
			if last.Outcome != session.OutcomeFailed || pe.Message != wantErr {
				rt.Fatalf("turn 1 last = %+v (error %s), want failed with %q", last, last.Error, wantErr)
			}
		} else if last.Outcome != session.OutcomeCompleted {
			rt.Fatalf("turn 1 outcome = %q, want completed", last.Outcome)
		}

		run(e2)
		got = efforts(p)
		if len(got) != wantReqs+1 || got[wantReqs] != sentEffort(e2) {
			rt.Fatalf("turn 2 efforts = %v, want %q at %d", got, sentEffort(e2), wantReqs)
		}
		if n := len(noticeParts(t, st, sid)); n != len(notes) {
			rt.Fatalf("turn 2 added notices: %d -> %d", len(notes), n)
		}
	})
}
