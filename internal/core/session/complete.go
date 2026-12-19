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
	// Cache token counts are parts of TokensInput; Cost is the USD cost of
	// the response (see MessageCost). Nil records nothing.
	TokensCacheRead  *int64
	TokensCacheWrite *int64
	// TokensReasoning is the reasoning part of TokensOutput; nil records NULL.
	TokensReasoning *int64
	Cost            *float64
	FinishReason    string
	// Snapshots of the step; empty when snapshots are off.
	SnapshotStart string
	SnapshotEnd   string
	ChangedFiles  []string
}

// CompleteMessage records the outcome of an assistant message, sets its
// completion time and publishes message.updated after the commit. In the same
// transaction the message's tokens and cost are added to the session totals;
// completing a message again adds only the difference to its earlier values.
// It returns ErrNotFound for an unknown message.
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
		var (
			sessionID           string
			oin, oout, ocr, ocw sql.NullInt64
			ocost               sql.NullFloat64
		)
		if err := tx.QueryRowContext(ctx, `SELECT session_id, tokens_input, tokens_output, tokens_cache_read,
  tokens_cache_write, cost FROM message WHERE id = ?`, messageID).Scan(&sessionID, &oin, &oout, &ocr, &ocw, &ocost); err != nil {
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
		var changed any
		if len(c.ChangedFiles) > 0 {
			b, err := json.Marshal(c.ChangedFiles)
			if err != nil {
				return err
			}
			changed = string(b)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE message SET outcome = ?, error = ?, tokens_input = ?, tokens_output = ?,
  tokens_cache_read = ?, tokens_cache_write = ?, cost = ?, tokens_reasoning = ?,
  finish_reason = ?, time_completed = ?, snapshot_start = ?, snapshot_end = ?, changed_files = ? WHERE id = ?`,
			c.Outcome, errArg, c.TokensInput, c.TokensOutput, c.TokensCacheRead, c.TokensCacheWrite, c.Cost, c.TokensReasoning,
			nullStr(c.FinishReason), now, nullStr(c.SnapshotStart), nullStr(c.SnapshotEnd), changed, messageID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ?, tokens_input = tokens_input + ?,
  tokens_output = tokens_output + ?, tokens_cache_read = tokens_cache_read + ?,
  tokens_cache_write = tokens_cache_write + ?, cost = cost + ? WHERE id = ?`, now,
			val(c.TokensInput)-oin.Int64, val(c.TokensOutput)-oout.Int64, val(c.TokensCacheRead)-ocr.Int64,
			val(c.TokensCacheWrite)-ocw.Int64, val(c.Cost)-ocost.Float64, sessionID); err != nil {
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

// val is the value of p, zero for nil.
func val[T int64 | float64](p *T) T {
	if p == nil {
		return 0
	}
	return *p
}
