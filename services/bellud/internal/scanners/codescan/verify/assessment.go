// Package verify holds the AI verification logic of the code scanner.
package verify

import (
	"encoding/json"
	"time"
	"unicode/utf8"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/redact"
)

// Verdicts a Verifier_Agent may return.
const (
	VerdictSupports = "supports"
	VerdictRejects  = "rejects"
)

// Verification_State values stored at Details.verification_state.
const (
	StateUnverified = "unverified"
	StateAISupports = "ai_supports"
	StateAIRejects  = "ai_rejects"
	StateConfirmed  = "confirmed"
)

// Evidence methods.
const (
	EvidenceDeterministic = "deterministic"
	EvidenceHuman         = "human"
)

// MaxReasonChars is the longest reason text that is stored.
const MaxReasonChars = 2000

// AssessmentEvidence is one quoted piece of evidence from the model.
type AssessmentEvidence struct {
	File      string `json:"file"` // Repository_Target-relative
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Excerpt   string `json:"excerpt"`
}

// FailedEvidenceItem records one evidence item that failed Deterministic_Evidence.
type FailedEvidenceItem struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Reason    string `json:"reason"` // file_missing | line_range_out_of_bounds | excerpt_not_found
}

// Assessment is persisted inside Details.assessment.
type Assessment struct {
	Verdict               string               `json:"verdict"`
	Reason                string               `json:"reason"`
	Evidence              []AssessmentEvidence `json:"evidence"`
	Model                 string               `json:"model"`
	PromptTemplateVersion string               `json:"prompt_template_version"`
	ReviewedAt            time.Time            `json:"reviewed_at"`
	EvidenceMethod        string               `json:"evidence_method,omitempty"`
	FailedEvidence        []FailedEvidenceItem `json:"failed_evidence,omitempty"`
}

// StateForVerdict maps a verdict to a Verification_State. It has no
// confirmed or dismissed branch. ok is false for any other verdict, in which
// case the caller leaves the state unchanged (Requirement 9.16).
func StateForVerdict(verdict string) (state string, ok bool) {
	switch verdict {
	case VerdictSupports:
		return StateAISupports, true
	case VerdictRejects:
		return StateAIRejects, true
	}
	return "", false
}

// Outcome is the result of evaluating an Assessment.
type Outcome struct {
	State          string
	EvidenceMethod string // "deterministic" only when State is confirmed
	Failed         []FailedEvidenceItem
}

// Evaluate checks every evidence item against repoRoot and returns the
// resulting state. confirmed requires verdict supports, at least one evidence
// item and every item passing. ok is false for an invalid verdict.
func Evaluate(repoRoot string, a Assessment) (Outcome, bool) {
	state, ok := StateForVerdict(a.Verdict)
	if !ok {
		return Outcome{}, false
	}
	out := Outcome{State: state}
	for _, ev := range a.Evidence {
		if pass, reason := CheckEvidence(repoRoot, ev); !pass {
			out.Failed = append(out.Failed, FailedEvidenceItem{
				File: ev.File, StartLine: ev.StartLine, EndLine: ev.EndLine, Reason: reason,
			})
		}
	}
	if a.Verdict == VerdictSupports && len(a.Evidence) > 0 && len(out.Failed) == 0 {
		out.State = StateConfirmed
		out.EvidenceMethod = EvidenceDeterministic
	}
	return out, true
}

// sanitizeReason redacts secrets and truncates to MaxReasonChars characters.
func sanitizeReason(s string) string {
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	red, err := redact.Text(s)
	if err != nil {
		red = redact.FailedPlaceholder
	}
	if r := []rune(red); len(r) > MaxReasonChars {
		red = string(r[:MaxReasonChars])
	}
	return red
}

// ApplyAssessment returns f with Details.verification_state and
// Details.assessment set from a. Status and Severity are never changed, and
// other Details keys are preserved. For an invalid verdict the finding is
// returned unchanged along with ok=false.
func ApplyAssessment(f findings.Finding, repoRoot string, a Assessment) (findings.Finding, bool, error) {
	out, ok := Evaluate(repoRoot, a)
	if !ok {
		return f, false, nil
	}
	details := map[string]any{}
	if len(f.Details) > 0 {
		if err := json.Unmarshal(f.Details, &details); err != nil {
			return f, false, err
		}
	}
	a.Reason = sanitizeReason(a.Reason)
	a.ReviewedAt = a.ReviewedAt.UTC()
	for i := range a.Evidence {
		a.Evidence[i].Excerpt = sanitizeReason(a.Evidence[i].Excerpt)
	}
	a.EvidenceMethod = out.EvidenceMethod
	a.FailedEvidence = out.Failed
	details["verification_state"] = out.State
	details["assessment"] = a
	body, err := json.Marshal(details)
	if err != nil {
		return f, false, err
	}
	f.Details = body
	return f, true, nil
}
