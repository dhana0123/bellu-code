package session

import (
	"context"
	"database/sql"
)

// BackgroundChild is a background subagent child whose result is still
// owed to its parent session.
type BackgroundChild struct {
	SessionID   string
	ParentID    string
	Agent       string
	TimeCreated int64
}

// AddBackgroundChild records that the result of child goes to parent. A
// second call for the same child keeps the first row.
func (s *Store) AddBackgroundChild(ctx context.Context, child, parent, agent string) error {
	return s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO background_child (session_id, parent_id, agent, time_created) VALUES (?,?,?,?)`,
			child, parent, agent, s.ms())
		return err
	})
}

// TakeBackgroundChild removes the row of child and reports whether there
// was one. The caller that gets true owns the delivery, so a result is
// delivered at most once.
func (s *Store) TakeBackgroundChild(ctx context.Context, child string) (bool, error) {
	var took bool
	err := s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM background_child WHERE session_id = ?`, child)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		took = n > 0
		return nil
	})
	return took, err
}

// BackgroundChildren lists every owed result, oldest first.
func (s *Store) BackgroundChildren(ctx context.Context) ([]BackgroundChild, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session_id, parent_id, agent, time_created FROM background_child ORDER BY time_created, session_id`)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	var out []BackgroundChild
	for rows.Next() {
		var b BackgroundChild
		if err := rows.Scan(&b.SessionID, &b.ParentID, &b.Agent, &b.TimeCreated); err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, b)
	}
	return out, wrapStorage(rows.Err())
}
