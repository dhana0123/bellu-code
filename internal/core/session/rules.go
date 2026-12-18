package session

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// PrefixRule is the id prefix of saved approvals.
const PrefixRule = "prl_"

// ErrConflict means an edit would duplicate another saved rule.
var ErrConflict = errors.New("session: conflicting saved rule")

// Rule is one saved approval of a project. permission.FromStore adapts the
// Store to the permission package.
type Rule struct {
	ID          string
	ProjectID   string
	Tool        string
	Pattern     string
	TimeCreated int64
	TimeUpdated int64
}

const ruleCols = `id, project_id, tool, pattern, time_created, time_updated`

func scanRule(r scanner) (Rule, error) {
	var x Rule
	err := r.Scan(&x.ID, &x.ProjectID, &x.Tool, &x.Pattern, &x.TimeCreated, &x.TimeUpdated)
	return x, err
}

// ruleTx runs fn in a write transaction under the store lock. ErrNotFound
// and ErrConflict returned by fn pass through unchanged.
func (s *Store) ruleTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapStorage(err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) {
			return err
		}
		return wrapStorage(err)
	}
	return wrapStorage(tx.Commit())
}

// ListRules returns the saved approvals of a project ("" lists every
// project), oldest first.
func (s *Store) ListRules(ctx context.Context, projectID string) ([]Rule, error) {
	q := `SELECT ` + ruleCols + ` FROM permission_rule`
	var args []any
	if projectID != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY time_created, id`, args...)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, r)
	}
	return out, wrapStorage(rows.Err())
}

// AddRules stores one rule per pattern for a project and tool, keeping an
// existing identical row, and returns the rows of the patterns.
func (s *Store) AddRules(ctx context.Context, projectID, tool string, patterns []string) ([]Rule, error) {
	var out []Rule
	err := s.ruleTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		for _, p := range patterns {
			if _, err := tx.ExecContext(ctx, `INSERT INTO permission_rule
				(id, project_id, tool, pattern, time_created, time_updated) VALUES (?,?,?,?,?,?)
				ON CONFLICT (project_id, tool, pattern) DO NOTHING`,
				newID(PrefixRule, now), projectID, tool, p, now.UnixMilli(), now.UnixMilli()); err != nil {
				return err
			}
			r, err := scanRule(tx.QueryRowContext(ctx, `SELECT `+ruleCols+
				` FROM permission_rule WHERE project_id = ? AND tool = ? AND pattern = ?`, projectID, tool, p))
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateRule changes a rule's tool or pattern. A duplicate of another rule
// of the project is ErrConflict.
func (s *Store) UpdateRule(ctx context.Context, id string, tool, pattern *string) (Rule, error) {
	var out Rule
	err := s.ruleTx(ctx, func(tx *sql.Tx) error {
		cur, err := scanRule(tx.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM permission_rule WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if tool != nil {
			cur.Tool = *tool
		}
		if pattern != nil {
			cur.Pattern = *pattern
		}
		if strings.TrimSpace(cur.Tool) == "" || cur.Pattern == "" {
			return ErrInvalid
		}
		cur.TimeUpdated = s.ms()
		if _, err := tx.ExecContext(ctx, `UPDATE permission_rule SET tool = ?, pattern = ?, time_updated = ? WHERE id = ?`,
			cur.Tool, cur.Pattern, cur.TimeUpdated, id); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		out = cur
		return nil
	})
	if err != nil {
		return Rule{}, err
	}
	return out, nil
}

// DeleteRule removes a rule and returns it.
func (s *Store) DeleteRule(ctx context.Context, id string) (Rule, error) {
	var out Rule
	err := s.ruleTx(ctx, func(tx *sql.Tx) error {
		r, err := scanRule(tx.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM permission_rule WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM permission_rule WHERE id = ?`, id); err != nil {
			return err
		}
		out = r
		return nil
	})
	if err != nil {
		return Rule{}, err
	}
	return out, nil
}

// GetSetting returns the JSON value of an app setting.
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_setting WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, wrapStorage(err)
	}
	return v, true, nil
}

// SetSetting stores the JSON value of an app setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.ruleTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO app_setting (key, value, time_updated) VALUES (?,?,?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value, time_updated = excluded.time_updated`,
			key, value, s.ms())
		return err
	})
}
