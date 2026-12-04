package findings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/store/sqlite"
)

// Verification_State values stored at Details.verification_state.
const (
	VerificationUnverified = "unverified"
	VerificationAISupports = "ai_supports"
	VerificationAIRejects  = "ai_rejects"
	VerificationConfirmed  = "confirmed"
	VerificationDismissed  = "dismissed"
)

// EvidenceHuman is the evidence_method recorded for a Human_Decision.
const EvidenceHuman = "human"

// VerificationStates lists every defined Verification_State.
var VerificationStates = []string{
	VerificationUnverified, VerificationAISupports, VerificationAIRejects, VerificationConfirmed, VerificationDismissed,
}

// ValidVerificationState reports whether v is a defined Verification_State.
func ValidVerificationState(v string) bool { return slices.Contains(VerificationStates, v) }

// HumanDecision is stored at Details.human_decision.
type HumanDecision struct {
	Decision string    `json:"decision"` // confirmed | dismissed
	User     string    `json:"user"`
	At       time.Time `json:"at"`
}

// RecordHumanDecision records a confirm or dismiss by a user: it sets
// Details.verification_state to the decision, Details.evidence_method to
// "human" and Details.human_decision with the user and a UTC time. Status and
// severity are unchanged. state must be confirmed or dismissed and the actor
// must be named (Requirement 9.8).
func (s *Store) RecordHumanDecision(ctx context.Context, id, state string, a Actor) error {
	if state != VerificationConfirmed && state != VerificationDismissed {
		return &InvalidError{Field: "decision", Msg: "must be confirmed or dismissed"}
	}
	if strings.TrimSpace(a.ID) == "" {
		return &InvalidError{Field: "actor", Msg: "required"}
	}
	now := s.now().UTC()
	return s.db.Write(ctx, s.ws, func(tx *sql.Tx) error {
		var body string
		err := tx.QueryRowContext(ctx, `SELECT body FROM finding WHERE workspace_id=? AND id=?`, s.ws, id).Scan(&body)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		details := map[string]any{}
		if err := json.Unmarshal([]byte(body), &details); err != nil {
			return fmt.Errorf("findings: bad details on %s: %w", id, err)
		}
		details["verification_state"] = state
		details["evidence_method"] = EvidenceHuman
		details["human_decision"] = HumanDecision{Decision: state, User: a.ID, At: now}
		out, err := json.Marshal(details)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finding SET body=? WHERE workspace_id=? AND id=?`, string(out), s.ws, id); err != nil {
			return err
		}
		if err := sqlite.AppendAudit(ctx, tx, s.ws, sqlite.AuditEntry{
			Actor: a.ID, Action: "finding.human_decision", Target: id, Outcome: state, At: now,
		}); err != nil {
			return fmt.Errorf("%w: %v", ErrAuditWriteFailed, err)
		}
		return nil
	})
}

// carryHumanDecision copies a stored Human_Decision from old Details into
// fresh Details so a re-report does not erase it.
func carryHumanDecision(old, fresh string) string {
	var o, n map[string]json.RawMessage
	if json.Unmarshal([]byte(old), &o) != nil || o["human_decision"] == nil {
		return fresh
	}
	if json.Unmarshal([]byte(fresh), &n) != nil || n == nil {
		n = map[string]json.RawMessage{}
	}
	for _, k := range []string{"human_decision", "verification_state", "evidence_method"} {
		if v, ok := o[k]; ok {
			n[k] = v
		}
	}
	b, err := json.Marshal(n)
	if err != nil {
		return fresh
	}
	return string(b)
}
