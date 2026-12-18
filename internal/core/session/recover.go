package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// KindInterrupted is the error kind stored on an assistant message whose
// step was cut off because the server stopped.
const KindInterrupted = "interrupted"

// ErrResumeBudget means an orphaned turn was resumed MaxResumes times; its
// claim was removed instead of taken over.
var ErrResumeBudget = errors.New("session: the turn was resumed too often")

// Settled counts what SettleStale closed.
type Settled struct {
	Tools       int // tool parts set to error
	Messages    int // assistant messages set to aborted
	Compactions int // compaction parts set to failed
}

// Any reports whether anything was settled.
func (s Settled) Any() bool { return s.Tools+s.Messages+s.Compactions > 0 }

// InterruptedError is the error JSON stored on an assistant message that a
// stopped server left without an outcome. It has the shape of a provider
// error with kind interrupted.
func InterruptedError(providerID, modelID, message string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{
		"provider": providerID, "model": modelID, "status": 0,
		"kind": KindInterrupted, "retryable": false, "message": message,
	})
	return b
}

const (
	textStepInterrupted       = "Interrupted: the server stopped during this step."
	textCompactionInterrupted = "Interrupted: the server stopped while the summary was written."
)

func toolInterrupted(tool string) string {
	if tool == "" {
		tool = "the tool"
	}
	return "Interrupted: the server stopped while " + tool + " ran."
}

// SettleStale closes what an interrupted turn of the session left open: tool
// parts still pending or running get status error with an interrupted
// message (a subagent part keeps its child session id in its metadata), an
// assistant message without an outcome gets outcome aborted with error kind
// interrupted, and a compaction part still running is marked failed. The
// Runner calls it, through BeginTurn, at the start of every drain of a
// session it holds the claim of; it never touches a session another live
// process runs.
func (s *Store) SettleStale(ctx context.Context, sessionID string) (Settled, error) {
	var out Settled
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sessionID); err != nil {
			return err
		}
		var err error
		out, err = settleTx(ctx, tx, sessionID, s.ms(), ev)
		return err
	})
	if err != nil {
		return Settled{}, err
	}
	return out, nil
}

func settleTx(ctx context.Context, tx *sql.Tx, sessionID string, now int64, ev *[]pending) (Settled, error) {
	var out Settled
	parts, err := openParts(ctx, tx, sessionID)
	if err != nil {
		return out, err
	}
	for _, p := range parts {
		var data map[string]json.RawMessage
		if json.Unmarshal(p.Data, &data) != nil {
			continue
		}
		var errText string
		if p.Type == PartTool {
			var name string
			_ = json.Unmarshal(data["tool"], &name)
			errText = toolInterrupted(name)
			if child := childSession(data["metadata"]); child != "" {
				errText += " Its subagent session is " + child + "."
			}
			data["status"] = json.RawMessage(`"error"`)
			data["time_end"] = mustRaw(now)
			out.Tools++
		} else {
			errText = textCompactionInterrupted
			data["status"] = json.RawMessage(`"failed"`)
			out.Compactions++
		}
		data["error"] = mustRaw(errText)
		b, err := json.Marshal(data)
		if err != nil {
			return out, err
		}
		p.Data, p.TimeUpdated = b, now
		if _, err := tx.ExecContext(ctx, `UPDATE part SET data = ?, time_updated = ? WHERE id = ?`,
			string(p.Data), p.TimeUpdated, p.ID); err != nil {
			return out, err
		}
		*ev = append(*ev, pending{event.TypeMessagePartUpdate, map[string]any{"part": p}})
	}

	open, err := loadMessages(ctx, tx, sessionID, `AND role = 'assistant' AND outcome IS NULL`)
	if err != nil {
		return out, err
	}
	for _, m := range open {
		m.Outcome = OutcomeAborted
		m.Error = InterruptedError(m.ProviderID, m.ModelID, textStepInterrupted)
		done := now
		m.TimeCompleted = &done
		if _, err := tx.ExecContext(ctx, `UPDATE message SET outcome = ?, error = ?, time_completed = ? WHERE id = ?`,
			m.Outcome, string(m.Error), now, m.ID); err != nil {
			return out, err
		}
		*ev = append(*ev, pending{event.TypeMessageUpdated, map[string]any{"message": m}})
		out.Messages++
	}
	if out.Any() {
		if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ? WHERE id = ?`, now, sessionID); err != nil {
			return out, err
		}
	}
	return out, nil
}

// openParts returns the tool parts still pending or running and the
// compaction parts still running of a session.
func openParts(ctx context.Context, tx *sql.Tx, sessionID string) ([]Part, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+partCols+` FROM part WHERE session_id = ? AND (
		(type = 'tool' AND json_extract(data, '$.status') IN ('pending', 'running')) OR
		(type = 'compaction' AND json_extract(data, '$.status') = 'running'))
		ORDER BY message_id, ordinal`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Part
	for rows.Next() {
		p, err := scanPart(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func childSession(meta json.RawMessage) string {
	var m struct {
		SessionID string `json:"session_id"`
	}
	if len(meta) == 0 || json.Unmarshal(meta, &m) != nil {
		return ""
	}
	return m.SessionID
}

func mustRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return b
}

// TakeOver takes an orphaned claim (no heartbeat for ClaimStale) for
// instance, in one transaction with SettleStale, and counts one more
// resume. When the turn was already resumed MaxResumes times it removes the
// claim instead and returns the old claim with ErrResumeBudget. A fresh
// claim fails with ErrClaimed and changes nothing; a missing one fails with
// ErrNotFound.
func (s *Store) TakeOver(ctx context.Context, sessionID, instance string) (Claim, error) {
	if instance == "" {
		return Claim{}, fmt.Errorf("%w: claim instance is required", ErrInvalid)
	}
	var (
		out   Claim
		spent bool
	)
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		c, ok, err := getClaim(ctx, tx, sessionID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		now := s.ms()
		if c.fresh(now) {
			return ErrClaimed
		}
		if _, err := settleTx(ctx, tx, sessionID, now, ev); err != nil {
			return err
		}
		if c.Resumes >= MaxResumes {
			spent, out = true, c
			_, err := tx.ExecContext(ctx, `DELETE FROM session_claim WHERE session_id = ?`, sessionID)
			return err
		}
		out = Claim{SessionID: sessionID, Instance: instance, Heartbeat: now, Resumes: c.Resumes + 1}
		_, err = tx.ExecContext(ctx, `UPDATE session_claim SET instance = ?, heartbeat = ?, resumes = ? WHERE session_id = ?`,
			out.Instance, out.Heartbeat, out.Resumes, sessionID)
		return err
	})
	if err != nil {
		return Claim{}, err
	}
	if spent {
		return out, ErrResumeBudget
	}
	return out, nil
}
