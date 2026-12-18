package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// PrefixArtifact is the id prefix of artifacts.
const PrefixArtifact = "art_"

// NewArtifactID returns a new sortable random artifact id.
func NewArtifactID() string { return newID(PrefixArtifact, time.Now()) }

// ArtifactFile is one file of an artifact.
type ArtifactFile struct {
	Path   string `json:"path" jsonschema:"Slash-separated path inside the artifact"`
	Size   int    `json:"size" jsonschema:"Size in bytes"`
	Binary bool   `json:"binary,omitempty" jsonschema:"The file is not UTF-8 text"`
}

// Artifact is a set of files the agent made for the user to look at. Each
// change makes a new version; the files of the current one are on disk.
type Artifact struct {
	ID          string         `json:"id"`
	SessionID   string         `json:"session_id"`
	Title       string         `json:"title"`
	Entry       string         `json:"entry" jsonschema:"The file shown first"`
	Files       []ArtifactFile `json:"files"`
	Version     int            `json:"version"`
	TimeCreated int64          `json:"time_created"`
	TimeUpdated int64          `json:"time_updated"`
}

const artifactCols = `id, session_id, title, entry, files_json, version, time_created, time_updated`

func scanArtifact(r scanner) (Artifact, error) {
	var (
		a     Artifact
		files string
	)
	if err := r.Scan(&a.ID, &a.SessionID, &a.Title, &a.Entry, &files, &a.Version, &a.TimeCreated, &a.TimeUpdated); err != nil {
		return a, err
	}
	return a, json.Unmarshal([]byte(files), &a.Files)
}

// CreateArtifact stores a new artifact of an existing session and publishes
// artifact.updated. The caller writes its files first.
func (s *Store) CreateArtifact(ctx context.Context, a Artifact) (Artifact, error) {
	if a.ID == "" {
		a.ID = NewArtifactID()
	}
	if a.Files == nil {
		a.Files = []ArtifactFile{}
	}
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, a.SessionID); err != nil {
			return err
		}
		files, err := json.Marshal(a.Files)
		if err != nil {
			return err
		}
		now := s.ms()
		a.TimeCreated, a.TimeUpdated = now, now
		if _, err := tx.ExecContext(ctx, `INSERT INTO artifact (`+artifactCols+`) VALUES (?,?,?,?,?,?,?,?)`,
			a.ID, a.SessionID, a.Title, a.Entry, string(files), a.Version, a.TimeCreated, a.TimeUpdated); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeArtifactUpdated, map[string]any{"artifact": a}})
		return nil
	})
	return a, err
}

// GetArtifact returns one artifact or ErrNotFound.
func (s *Store) GetArtifact(ctx context.Context, id string) (Artifact, error) {
	a, err := scanArtifact(s.db.QueryRowContext(ctx, `SELECT `+artifactCols+` FROM artifact WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, ErrNotFound
	}
	return a, wrapStorage(err)
}

// ListArtifacts returns the artifacts of a session, oldest first; an empty
// sessionID lists every artifact.
func (s *Store) ListArtifacts(ctx context.Context, sessionID string) ([]Artifact, error) {
	q, args := `SELECT `+artifactCols+` FROM artifact ORDER BY time_created, id`, []any{}
	if sessionID != "" {
		q, args = `SELECT `+artifactCols+` FROM artifact WHERE session_id = ? ORDER BY time_created, id`, []any{sessionID}
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Artifact{}
	for rows.Next() {
		a, err := scanArtifact(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, a)
	}
	return out, wrapStorage(rows.Err())
}

// SaveArtifact writes a new version of an artifact when its stored version
// is still prev, and publishes artifact.updated. A changed version (a
// concurrent update) fails with ErrInvalid; a missing artifact with
// ErrNotFound.
func (s *Store) SaveArtifact(ctx context.Context, a Artifact, prev int) (Artifact, error) {
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		files, err := json.Marshal(a.Files)
		if err != nil {
			return err
		}
		a.TimeUpdated = s.ms()
		res, err := tx.ExecContext(ctx, `UPDATE artifact SET title = ?, entry = ?, files_json = ?, version = ?, time_updated = ?
			WHERE id = ? AND version = ?`, a.Title, a.Entry, string(files), a.Version, a.TimeUpdated, a.ID, prev)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if err := mustExist(ctx, tx, `SELECT 1 FROM artifact WHERE id = ?`, a.ID); err != nil {
				return err
			}
			return ErrInvalid
		}
		*ev = append(*ev, pending{event.TypeArtifactUpdated, map[string]any{"artifact": a}})
		return nil
	})
	return a, err
}

// DeleteArtifact removes an artifact row and publishes artifact.deleted.
func (s *Store) DeleteArtifact(ctx context.Context, id string) error {
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		var sid string
		if err := tx.QueryRowContext(ctx, `SELECT session_id FROM artifact WHERE id = ?`, id).Scan(&sid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM artifact WHERE id = ?`, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeArtifactDeleted, map[string]any{"artifact_id": id, "session_id": sid}})
		return nil
	})
}
