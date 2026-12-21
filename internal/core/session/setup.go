package session

import (
	"context"
	"database/sql"
)

// SetupState is the stored part of first-run setup: only the user's choices.
// Step completion is derived by the caller on every read.
type SetupState struct {
	IntelSkipped bool
	FinishedAt   int64 // epoch ms, 0 until Finish
	DismissedAt  int64 // epoch ms, 0 until Dismiss
}

// SetupState returns the stored setup choices. It never writes.
func (s *Store) SetupState(ctx context.Context) (SetupState, error) {
	return readSetup(ctx, s.db)
}

type setupQuerier interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func readSetup(ctx context.Context, q setupQuerier) (SetupState, error) {
	var skipped int
	var fin, dis sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT intel_skipped, finished_at, dismissed_at FROM setup_state WHERE id = 1`).
		Scan(&skipped, &fin, &dis)
	if err != nil {
		return SetupState{}, wrapStorage(err)
	}
	return SetupState{IntelSkipped: skipped != 0, FinishedAt: fin.Int64, DismissedAt: dis.Int64}, nil
}

// SkipIntel records that the user chose to continue without Intel.
func (s *Store) SkipIntel(ctx context.Context) (SetupState, error) {
	return s.setupWrite(ctx, `UPDATE setup_state SET intel_skipped = 1 WHERE id = 1`)
}

// Finish records the first completion time. A repeat call keeps the first time.
func (s *Store) Finish(ctx context.Context) (SetupState, error) {
	return s.setupWrite(ctx,
		`UPDATE setup_state SET finished_at = COALESCE(finished_at, ?) WHERE id = 1`, s.ms())
}

// Dismiss records the first time the user dismissed the setup card. A repeat
// call keeps the first time.
func (s *Store) Dismiss(ctx context.Context) (SetupState, error) {
	return s.setupWrite(ctx,
		`UPDATE setup_state SET dismissed_at = COALESCE(dismissed_at, ?) WHERE id = 1`, s.ms())
}

func (s *Store) setupWrite(ctx context.Context, q string, args ...any) (SetupState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SetupState{}, wrapStorage(err)
	}
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		_ = tx.Rollback()
		return SetupState{}, wrapStorage(err)
	}
	st, err := readSetup(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		return SetupState{}, err
	}
	if err := tx.Commit(); err != nil {
		return SetupState{}, wrapStorage(err)
	}
	return st, nil
}
