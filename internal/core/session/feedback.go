package session

import (
	"context"
	"database/sql"
	"fmt"
)

// Feedback is a good/bad rating of one message.
type Feedback struct {
	MessageID   string `json:"message_id"`
	SessionID   string `json:"session_id"`
	Value       string `json:"value" jsonschema:"good or bad"`
	TimeUpdated int64  `json:"time_updated"`
}

// SetMessageFeedback stores value ("good" or "bad") for a message of the
// session, replacing any earlier value. A message that is not in the session
// fails with ErrNotFound, another value with ErrInvalid.
func (s *Store) SetMessageFeedback(ctx context.Context, sessionID, messageID, value string) (Feedback, error) {
	if value != "good" && value != "bad" {
		return Feedback{}, fmt.Errorf("%w: feedback value must be good or bad", ErrInvalid)
	}
	f := Feedback{MessageID: messageID, SessionID: sessionID, Value: value}
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM message WHERE id = ? AND session_id = ?`, messageID, sessionID); err != nil {
			return err
		}
		f.TimeUpdated = s.ms()
		_, err := tx.ExecContext(ctx, `INSERT INTO message_feedback (message_id, session_id, value, time_updated) VALUES (?,?,?,?)
			ON CONFLICT(message_id) DO UPDATE SET value = excluded.value, time_updated = excluded.time_updated`,
			f.MessageID, f.SessionID, f.Value, f.TimeUpdated)
		return err
	})
	return f, err
}

// DeleteMessageFeedback removes the value of a message. Deleting a value
// that is not set succeeds.
func (s *Store) DeleteMessageFeedback(ctx context.Context, sessionID, messageID string) error {
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM message_feedback WHERE message_id = ? AND session_id = ?`, messageID, sessionID)
		return err
	})
}

// ListMessageFeedback returns the values set in a session, oldest message
// first; an empty (non-nil) slice when there are none.
func (s *Store) ListMessageFeedback(ctx context.Context, sessionID string) ([]Feedback, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT message_id, session_id, value, time_updated FROM message_feedback
		WHERE session_id = ? ORDER BY message_id`, sessionID)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Feedback{}
	for rows.Next() {
		var f Feedback
		if err := rows.Scan(&f.MessageID, &f.SessionID, &f.Value, &f.TimeUpdated); err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, f)
	}
	return out, wrapStorage(rows.Err())
}
