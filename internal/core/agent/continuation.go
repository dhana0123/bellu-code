package agent

import (
	"context"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Synthetic texts (written for Bellu). Each is stored as a user message
// with Synthetic set and is sent to the model as plain user text.
const (
	// textContinue follows an attempt that failed after it produced output.
	textContinue = "Your previous reply was cut off by a connection problem. " +
		"Continue exactly where it stopped and do not repeat what you already wrote."
	// textSplit follows a step that finished with reason length.
	textSplit = "Your previous reply hit the output token limit. Keep going, but in smaller " +
		"pieces: write less per reply and split large file changes into several edits."
	// textRestart starts a turn resumed after a server restart.
	textRestart = "The Bellu server was restarted and cut your last turn short. " +
		"Resume the task from its current state and skip the steps that are already done."
)

// textEmpty follows a step that finished with stop and no visible output
// (same text as OpenCode's CONTINUE_AFTER_EMPTY_RESPONSE).
const textEmpty = "Your previous response had no visible output. Continue and produce a visible response."

// MaxEmptyInRow is the number of consecutive empty responses after which
// the turn fails.
const MaxEmptyInRow = 3

// emptyResponseError is the failure of a turn whose replies were empty
// MaxEmptyInRow times in a row.
func emptyResponseError(providerID, model string) *provider.Error {
	return provider.NewError(providerID, model, 0, provider.KindServer,
		fmt.Sprintf("the model returned an empty response %d times in a row", MaxEmptyInRow))
}

// textWrapUp ends the request of the step that reaches the agent's step
// limit, as an assistant-role message like OpenCode's MAX_STEPS_PROMPT
// (runner/llm.ts). It is sent with that request only and never stored.
const textWrapUp = "This is your last step: tools won't run. Reply with what you did, what's left, and what to do next."

// textToolsOff is the error result of a tool call in the wrap-up step's
// answer; the call is not run.
const textToolsOff = "tools are off after the step limit"

// MaxLengthInRow is the number of consecutive `length` finishes after which
// the turn fails with output_limit.
const MaxLengthInRow = 3

// nextLengthRow returns the count of consecutive `length` finishes after a
// completed step that finished with reason, and whether the turn fails.
func nextLengthRow(row int, reason provider.FinishReason) (int, bool) {
	if reason != provider.FinishLength {
		return 0, false
	}
	row++
	return row, row >= MaxLengthInRow
}

// outputLimitError is the failure of a turn whose replies hit the output
// limit MaxLengthInRow times in a row.
func outputLimitError(providerID, model string) *provider.Error {
	return provider.NewError(providerID, model, 0, provider.KindOutputLimit,
		fmt.Sprintf("the model reached its output limit %d times in a row", MaxLengthInRow))
}

// unknownFinishError is the retryable failure of a stream that ended with a
// finish reason the adapter could not map.
func unknownFinishError(providerID, model string) *provider.Error {
	return provider.NewError(providerID, model, 0, provider.KindServer, "the model ended its reply for an unknown reason")
}

// addSynthetic stores text as a synthetic user message of the turn.
func (t *turn) addSynthetic(text string) error {
	d := t.r.d
	ctx := context.Background()
	msgID := session.NewMessageID()
	if err := d.Store.AppendMessage(ctx, session.Message{
		ID: msgID, SessionID: d.SessionID, Role: session.RoleUser, TurnID: t.id,
		Agent: t.in.Agent.Name, Synthetic: true,
	}); err != nil {
		return err
	}
	return d.Store.UpsertPart(ctx, session.Part{
		ID: session.NewPartID(), MessageID: msgID, Type: session.PartText,
		Data: mustJSON(map[string]any{"text": text}),
	})
}
