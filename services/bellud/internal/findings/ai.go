package findings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/store/sqlite"
)

// AI verifier verdicts stored at Details.assessment.verdict (Requirement 21.2).
const (
	VerdictSupports = "supports"
	VerdictRejects  = "rejects"
	VerdictUnsure   = "unsure"
)

// EvidenceAI is the evidence_method recorded on an AI assessment.
const EvidenceAI = "ai"

// DefaultAIVerifyTimeout bounds one verifier call.
const DefaultAIVerifyTimeout = 60 * time.Second

// AIResult is what an AI verifier returns for one code Finding.
type AIResult struct {
	Verdict  string // supports | rejects | unsure
	Evidence string // the verifier's evidence text
	Model    string
}

// AIVerifier is the model call, run in bellud only (Requirement 21.4). code
// is the Finding's `context` field (up to 10 lines each side).
type AIVerifier interface {
	Verify(ctx context.Context, f Finding, code string) (AIResult, error)
}

// ValidVerdict reports whether v is supports, rejects or unsure.
func ValidVerdict(v string) bool {
	return v == VerdictSupports || v == VerdictRejects || v == VerdictUnsure
}

// normalizeAIResult maps an error or an undefined verdict to unsure and keeps
// the evidence text (Requirement 21.3).
func normalizeAIResult(r AIResult, err error) AIResult {
	if err != nil {
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "verifier timed out"
		}
		return AIResult{Verdict: VerdictUnsure, Evidence: "verifier failed: " + reason, Model: r.Model}
	}
	if !ValidVerdict(r.Verdict) {
		return AIResult{Verdict: VerdictUnsure, Evidence: r.Evidence, Model: r.Model}
	}
	return r
}

// VerifyWithAI runs v on the code Finding id and stores the outcome with
// RecordAIAssessment. A verifier error, a timeout or an undefined
// verdict is stored as unsure and the Finding is kept (Requirement 21.3).
// timeout <= 0 uses DefaultAIVerifyTimeout.
func (s *Store) VerifyWithAI(ctx context.Context, id string, v AIVerifier, timeout time.Duration) (AIResult, error) {
	f, _, err := s.Get(ctx, id)
	if err != nil {
		return AIResult{}, err
	}
	if f.Type != TypeCodeVulnerability {
		return AIResult{}, &InvalidError{Field: "type", Msg: "AI verification applies to code findings only"}
	}
	var d struct {
		Context string `json:"context"`
	}
	if len(f.Details) > 0 {
		_ = json.Unmarshal(f.Details, &d)
	}
	if timeout <= 0 {
		timeout = DefaultAIVerifyTimeout
	}
	vctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, verr := v.Verify(vctx, f, d.Context)
	if verr == nil && vctx.Err() != nil {
		verr = vctx.Err()
	}
	if ctx.Err() != nil { // the caller gave up: store nothing
		return AIResult{}, ctx.Err()
	}
	res = normalizeAIResult(res, verr)
	return res, s.RecordAIAssessment(ctx, id, res)
}

// RecordAIAssessment stores the verdict and evidence text at
// Details.assessment and sets Details.verification_state to ai_supports,
// ai_rejects or unverified. A Human_Decision (confirmed or dismissed) keeps its
// state. Status and severity are unchanged (Requirement 21.2). An undefined
// verdict is stored as unsure.
func (s *Store) RecordAIAssessment(ctx context.Context, id string, r AIResult) error {
	r = normalizeAIResult(r, nil)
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
		if strings.TrimSpace(body) != "" {
			if err := json.Unmarshal([]byte(body), &details); err != nil {
				return fmt.Errorf("findings: bad details on %s: %w", id, err)
			}
		}
		details["assessment"] = map[string]any{
			"verdict":         r.Verdict,
			"reason":          r.Evidence,
			"evidence":        []string{r.Evidence},
			"model":           r.Model,
			"reviewed_at":     now,
			"evidence_method": EvidenceAI,
		}
		if cur, _ := details["verification_state"].(string); cur != VerificationConfirmed && cur != VerificationDismissed {
			switch r.Verdict {
			case VerdictSupports:
				details["verification_state"] = VerificationAISupports
			case VerdictRejects:
				details["verification_state"] = VerificationAIRejects
			default:
				details["verification_state"] = VerificationUnverified
			}
		}
		out, err := json.Marshal(details)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finding SET body=? WHERE workspace_id=? AND id=?`, string(out), s.ws, id); err != nil {
			return err
		}
		if err := sqlite.AppendAudit(ctx, tx, s.ws, sqlite.AuditEntry{
			Actor: "bellud-ai", Action: "finding.ai_assessment", Target: id, Outcome: r.Verdict, At: now,
		}); err != nil {
			return fmt.Errorf("%w: %v", ErrAuditWriteFailed, err)
		}
		return nil
	})
}
