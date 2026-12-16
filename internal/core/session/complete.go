package session

import (
	"context"
	"encoding/json"
	"fmt"

	"database/sql"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// Completion is the final state recorded on an assistant message when its
// step ends.
type Completion struct {
	Outcome      string // one of the Outcome constants
	Error        json.RawMessage
	TokensInput  *int64
	TokensOutput *int64
	FinishReason string
}

// CompleteMessage records the outcome of an assistant message, sets its
// completion time and publishes message.updated after the commit. It returns
// ErrNotFound for an unknown message.
func (s *Store) CompleteMessage(ctx context.Context, messageID string, c Completion) error {
	switch c.Outcome {
	case OutcomeCompleted, OutcomeAborted, OutcomeFailed:
	default:
		return fmt.Errorf("%w: unknown outcome %q", ErrInvalid, c.Outcome)
	}
	if len(c.Error) > 0 && !json.Valid(c.Error) {
		return fmt.Errorf("%w: error is not valid JSON", ErrInvalid)
	}
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		var sessionID string
		if err := tx.QueryRowContext(ctx, `SELECT session_id FROM message WHERE id = ?`, messageID).Scan(&sessionID); err != nil {
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			return err
		}
		now := s.ms()
		var errArg any
		if len(c.Error) > 0 {
			errArg = string(c.Error)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE message SET outcome = ?, error = ?, tokens_input = ?, tokens_output = ?,
  finish_reason = ?, time_completed = ? WHERE id = ?`,
			c.Outcome, errArg, c.TokensInput, c.TokensOutput, nullStr(c.FinishReason), now, messageID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ? WHERE id = ?`, now, sessionID); err != nil {
			return err
		}
		msgs, err := loadMessages(ctx, tx, sessionID, `AND id = ?`, messageID)
		if err != nil {
			return err
		}
		if len(msgs) != 1 {
			return ErrNotFound
		}
		*ev = append(*ev, pending{event.TypeMessageUpdated, map[string]any{"message": msgs[0]}})
		return nil
	})
}
