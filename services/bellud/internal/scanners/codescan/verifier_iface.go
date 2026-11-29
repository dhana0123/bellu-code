package codescan

import (
	"context"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
)

// AssessmentStore saves verified findings and records per-finding errors.
type AssessmentStore interface {
	Save(f findings.Finding) error
	ScannerError(input, cause string) error
}

// VerifyOutcome summarises one verification pass for the job record.
type VerifyOutcome struct {
	CostUSD    float64
	Reviewed   int
	Unverified int
	// StopNote is non-empty when a budget or findings limit stopped the pass.
	StopNote string
}

// Verifier is the AI verification pass. The verify package implements it
// (see verify.Wrap); codescan depends only on this interface, which avoids an
// import cycle because verify imports codescan for Budget.
type Verifier interface {
	// Model is the configured model id; it feeds the skip-unchanged digest.
	Model() string
	// PromptVersion identifies the prompt template; it feeds the digest.
	PromptVersion() string
	Run(ctx context.Context, repoPath string, in []findings.Finding, store AssessmentStore) (VerifyOutcome, error)
}

// SetVerifier installs the verifier. It is kept only when code_scan
// verifier_enabled is true and v is non-nil; otherwise the adapter holds a
// nil Verifier and makes no LLM call. Call it before the adapter runs.
func (a *Adapter) SetVerifier(v Verifier) {
	if !a.opts.VerifierEnabled || v == nil {
		a.verifier = nil
		return
	}
	a.verifier = v
}
