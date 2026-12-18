package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// SetRevert stages rv on a session; rv.MessageID must be a message of it.
func (s *Store) SetRevert(ctx context.Context, id string, rv Revert) (Session, error) {
	if rv.MessageID == "" {
		return Session{}, fmt.Errorf("%w: message id is required", ErrInvalid)
	}
	if rv.Files == nil {
		rv.Files = []RevertFile{}
	}
	return s.updateRevert(ctx, id, &rv)
}

// ClearRevert removes a staged revert; the hidden messages show again.
func (s *Store) ClearRevert(ctx context.Context, id string) (Session, error) {
	return s.updateRevert(ctx, id, nil)
}

func (s *Store) updateRevert(ctx context.Context, id string, rv *Revert) (Session, error) {
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		var val any
		if rv != nil {
			if err := mustExist(ctx, tx, `SELECT 1 FROM message WHERE id = ? AND session_id = ?`, rv.MessageID, id); err != nil {
				return err
			}
			b, err := json.Marshal(rv)
			if err != nil {
				return err
			}
			val = string(b)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET revert = ?, time_updated = ? WHERE id = ?`, val, s.ms(), id); err != nil {
			return err
		}
		var err error
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// CommitRevert deletes the messages a staged revert hides (seq ≥ the
// boundary message) in one transaction, clears the revert and publishes
// message.removed for each. The current instruction state falls back to the
// newest surviving instruction update or to the baseline. It does nothing
// when no revert is staged.
func (s *Store) CommitRevert(ctx context.Context, id string) (Session, error) {
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		sess, err := getSession(ctx, tx, id)
		if err != nil {
			return err
		}
		if sess.Revert == nil {
			out = sess
			return nil
		}
		var seq int64
		if err := tx.QueryRowContext(ctx, `SELECT seq FROM message WHERE id = ? AND session_id = ?`, sess.Revert.MessageID, id).Scan(&seq); err != nil {
			if err == sql.ErrNoRows {
				seq = -1 // boundary gone: nothing to delete
			} else {
				return err
			}
		}
		if seq >= 0 {
			rows, err := tx.QueryContext(ctx, `SELECT id FROM message WHERE session_id = ? AND seq >= ? ORDER BY seq`, id, seq)
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var mid string
				if err := rows.Scan(&mid); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, mid)
			}
			rows.Close()
			if _, err := tx.ExecContext(ctx, `DELETE FROM message WHERE session_id = ? AND seq >= ?`, id, seq); err != nil {
				return err
			}
			for _, mid := range ids {
				*ev = append(*ev, pending{event.TypeMessageRemoved, map[string]any{"session_id": id, "message_id": mid}})
			}
			// Deleted update messages took their rows with them.
			if err := resetInstructions(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET revert = NULL, time_updated = ? WHERE id = ?`, s.ms(), id); err != nil {
			return err
		}
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// Visible drops the messages a staged revert hides: those with seq at or
// after the boundary message. Without a revert it returns msgs unchanged.
func Visible(msgs []MessageWithParts, rv *Revert) []MessageWithParts {
	if rv == nil {
		return msgs
	}
	for i, m := range msgs {
		if m.Message.ID == rv.MessageID {
			return msgs[:i:i]
		}
	}
	return msgs
}
