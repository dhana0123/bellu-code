package agent_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var allEfforts = []provider.Effort{
	provider.EffortNone,
	provider.EffortOff,
	provider.EffortLow,
	provider.EffortMedium,
	provider.EffortHigh,
}

func effortGen() *rapid.Generator[provider.Effort] {
	return rapid.SampledFrom(allEfforts)
}

// Feature: reasoning-timeline-parity, Property 2: Effort resolution tables
//
// **Validates: Requirements 2.5, 2.8, 2.9, 2.10, 3.1, 4.4**
func TestProperty2EffortResolutionTables(t *testing.T) {
	// rapid runs 100 checks by default; the input space here is small, so
	// every combination is reached.
	rapid.Check(t, func(t *rapid.T) {
		e := effortGen().Draw(t, "effort")
		capable := rapid.Bool().Draw(t, "capable")
		off := rapid.Bool().Draw(t, "off")
		wrapUp := rapid.Bool().Draw(t, "wrapUp")

		// RecordEffort.
		rec := agent.RecordEffort(e, capable)
		var wantRec provider.Effort
		switch {
		case !capable:
			wantRec = provider.EffortNone
		case e == provider.EffortNone:
			wantRec = provider.EffortMedium
		default:
			wantRec = e
		}
		if rec != wantRec {
			t.Fatalf("RecordEffort(%q, %v) = %q, want %q", e, capable, rec, wantRec)
		}

		// StepEffort.
		step := agent.StepEffort(e, capable, off, wrapUp)
		var wantStep provider.Effort
		switch {
		case !capable || off || wrapUp:
			wantStep = provider.EffortNone
		case e == provider.EffortNone:
			wantStep = provider.EffortMedium
		default:
			wantStep = e
		}
		if step != wantStep {
			t.Fatalf("StepEffort(%q, %v, %v, %v) = %q, want %q", e, capable, off, wrapUp, step, wantStep)
		}

		// SubagentEffort.
		models := []string{"", "anthropic/claude", "openai/gpt-5", "google/gemini"}
		parentModel := rapid.OneOf(rapid.SampledFrom(models), rapid.String()).Draw(t, "parentModel")
		childModel := parentModel
		if !rapid.Bool().Draw(t, "sameModel") {
			childModel = rapid.OneOf(rapid.SampledFrom(models), rapid.String()).Draw(t, "childModel")
		}
		childCapable := rapid.Bool().Draw(t, "childCapable")
		sub := agent.SubagentEffort(e, parentModel, childModel, childCapable)
		var wantSub provider.Effort
		if parentModel != "" && parentModel == childModel {
			wantSub = e
		} else {
			wantSub = agent.RecordEffort(provider.EffortNone, childCapable)
		}
		if sub != wantSub {
			t.Fatalf("SubagentEffort(%q, %q, %q, %v) = %q, want %q",
				e, parentModel, childModel, childCapable, sub, wantSub)
		}
	})
}
