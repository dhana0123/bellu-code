package session

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
)

// Project is one folder sessions work in.
type Project struct {
	ID          string `json:"id"`
	Root        string `json:"root" jsonschema:"Absolute folder of the project"`
	Name        string `json:"name"`
	Color       string `json:"color" jsonschema:"Colour token; empty is automatic"`
	TimeCreated int64  `json:"time_created"`
	LastUsed    int64  `json:"last_used" jsonschema:"Epoch milliseconds of the last session start; 0 when none"`
}

// ProjectUpdate is a partial edit of a project; nil fields stay as they are.
// The caller has validated Root.
type ProjectUpdate struct {
	Name  *string
	Color *string
	Root  *string
}

const projectCols = `id, root, name, color, time_created, last_used`

func scanProject(r scanner) (Project, error) {
	var p Project
	err := r.Scan(&p.ID, &p.Root, &p.Name, &p.Color, &p.TimeCreated, &p.LastUsed)
	return p, err
}

// ProjectID is the id of the project rooted at root: it comes from the path,
// so the same folder always gets the same id. The path is cleaned first.
func ProjectID(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return "prj_" + hex.EncodeToString(sum[:8])
}

// ListProjects returns the open projects, most recently used first, then
// newest first, then by id.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectCols+` FROM project WHERE time_closed IS NULL
		ORDER BY last_used DESC, time_created DESC, id ASC`)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, p)
	}
	return out, wrapStorage(rows.Err())
}

// GetProject returns the open project or ErrNotFound; a closed project counts
// as absent.
func (s *Store) GetProject(ctx context.Context, id string) (Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectCols+` FROM project WHERE id = ? AND time_closed IS NULL`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return p, wrapStorage(err)
}

// AddProject records the folder root (cleaned, absolute) as a project and
// returns it. A folder that is already an open project returns the existing
// row and created false; a closed one is reopened (created false) with its
// sessions. name defaults to the folder's base name.
func (s *Store) AddProject(ctx context.Context, root, name string) (p Project, created bool, err error) {
	root = filepath.Clean(root)
	if name == "" {
		name = filepath.Base(root)
	}
	err = s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO project (id, root, name, time_created) VALUES (?, ?, ?, ?)`,
			ProjectID(root), root, name, s.now().UnixMilli())
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		created = n > 0
		if _, err := tx.ExecContext(ctx, `UPDATE project SET time_closed = NULL WHERE root = ? AND time_closed IS NOT NULL`, root); err != nil {
			return err
		}
		p, err = scanProject(tx.QueryRowContext(ctx, `SELECT `+projectCols+` FROM project WHERE root = ?`, root))
		return err
	})
	if err != nil {
		return Project{}, false, err
	}
	return p, created, nil
}

// UpdateProject applies u to an open project and returns it. A new root also
// rewrites every session directory that equals the old root, in the same
// transaction. A root that another project already has gives ErrConflict.
func (s *Store) UpdateProject(ctx context.Context, id string, u ProjectUpdate) (Project, error) {
	var out Project
	err := s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		cur, err := scanProject(tx.QueryRowContext(ctx,
			`SELECT `+projectCols+` FROM project WHERE id = ? AND time_closed IS NULL`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if u.Name != nil {
			cur.Name = *u.Name
		}
		if u.Color != nil {
			cur.Color = *u.Color
		}
		oldRoot := cur.Root
		if u.Root != nil {
			cur.Root = filepath.Clean(*u.Root)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project SET name = ?, color = ?, root = ? WHERE id = ?`,
			cur.Name, cur.Color, cur.Root, id); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		if cur.Root != oldRoot {
			if _, err := tx.ExecContext(ctx, `UPDATE session SET directory = ? WHERE directory = ?`, cur.Root, oldRoot); err != nil {
				return err
			}
		}
		out = cur
		return nil
	})
	if err != nil {
		return Project{}, err
	}
	return out, nil
}

// CloseProject hides an open project and its sessions from lists. The rows
// stay, so adding the folder again brings everything back. A project that is
// already closed or unknown gives ErrNotFound.
func (s *Store) CloseProject(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE project SET time_closed = ? WHERE id = ? AND time_closed IS NULL`,
		s.now().UnixMilli(), id)
	if err != nil {
		return wrapStorage(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchProject sets last_used to now, or one past the highest value of any
// project when the clock is not ahead of it, so the project sorts first.
func (s *Store) TouchProject(ctx context.Context, id string) (Project, error) {
	var out Project
	err := s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		var max int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(last_used), 0) FROM project`).Scan(&max); err != nil {
			return err
		}
		at := s.now().UnixMilli()
		if at <= max {
			at = max + 1 // strictly after every other project, so it sorts first
		}
		res, err := tx.ExecContext(ctx, `UPDATE project SET last_used = ? WHERE id = ? AND time_closed IS NULL`, at, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		out, err = scanProject(tx.QueryRowContext(ctx, `SELECT `+projectCols+` FROM project WHERE id = ?`, id))
		return err
	})
	if err != nil {
		return Project{}, err
	}
	return out, nil
}

// CountSessionsByProject returns the number of sessions per project id, for
// every project that has at least one.
func (s *Store) CountSessionsByProject(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project_id, COUNT(*) FROM session GROUP BY project_id`)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, wrapStorage(err)
		}
		out[id] = n
	}
	return out, wrapStorage(rows.Err())
}

// ListAllSessions returns the sessions of every open project, newest first.
func (s *Store) ListAllSessions(ctx context.Context) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+qualified(sessionCols)+` FROM session s JOIN project p ON p.id = s.project_id
		WHERE p.time_closed IS NULL ORDER BY s.time_updated DESC, s.id DESC`)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		ses, err := scanSession(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, ses)
	}
	return out, wrapStorage(rows.Err())
}

// qualified prefixes each column of a comma-separated list with the alias s.
func qualified(cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = "s." + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}
