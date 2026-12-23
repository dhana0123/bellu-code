package agent

import (
	"errors"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// noticeLimit is the number of runes of the provider message kept in the
// reasoning-off notice (Req 4.3).
const noticeLimit = 500

// noticePrefix starts the text of the reasoning-off notice.
const noticePrefix = "Reasoning was turned off for this turn: "

// StepEffort is the effort sent on one step (Req 2.5, 2.8, 3.1, 3.2, 4.4, D6).
//
//	capable false            -> ""
//	off (fallback ran) true  -> ""
//	wrapUp true              -> ""
//	recorded ""              -> medium
//	otherwise                -> recorded (off included)
func StepEffort(recorded provider.Effort, capable, off, wrapUp bool) provider.Effort {
	if !capable || off || wrapUp {
		return provider.EffortNone
	}
	if recorded == provider.EffortNone {
		return provider.EffortMedium
	}
	return recorded
}

// RecordEffort is the value stored on a user message (Req 2.5, 2.6).
//
//	!capable -> ""; requested "" -> medium; else requested.
func RecordEffort(requested provider.Effort, capable bool) provider.Effort {
	if !capable {
		return provider.EffortNone
	}
	if requested == provider.EffortNone {
		return provider.EffortMedium
	}
	return requested
}

// SubagentEffort is the effort of a subagent prompt (Req 2.9, 2.10). On the
// same "provider/model" as the parent it is the parent's effort, off
// included; otherwise RecordEffort("", childCapable).
func SubagentEffort(parent provider.Effort, parentModel, childModel string, childCapable bool) provider.Effort {
	if parentModel != "" && parentModel == childModel {
		return parent
	}
	return RecordEffort(provider.EffortNone, childCapable)
}

// recordedEffort returns the reasoning_effort of the newest non-synthetic
// user message in history, or "" when there is none or it holds no valid
// effort (Req 2.7).
func recordedEffort(history []session.MessageWithParts) provider.Effort {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i].Message
		if m.Role != session.RoleUser || m.Synthetic {
			continue
		}
		e, _ := provider.ParseEffort(m.ReasoningEffort)
		return e
	}
	return provider.EffortNone
}

// fallbackApplies reports whether a failed step is redone once without
// reasoning (Req 4.1, 4.2): the error is a provider error of kind
// invalid_request for a request that carried reasoning options, the attempt
// produced no output, and the turn has not fallen back yet.
func fallbackApplies(err error, output, already bool) bool {
	if err == nil || output || already {
		return false
	}
	var pe *provider.Error
	if !errors.As(err, &pe) {
		return false
	}
	return pe.Kind == provider.KindInvalidRequest && pe.ReasoningSent
}

// noticeText is the text of the reasoning-off notice (Req 4.3): a fixed
// prefix and the first 500 runes of the provider message.
func noticeText(providerMsg string) string {
	r := []rune(providerMsg)
	if len(r) > noticeLimit {
		r = r[:noticeLimit]
	}
	return noticePrefix + string(r)
}
