package verify

import (
	"context"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/codescan"
)

type wrapped struct {
	v     *Verifier
	model string
}

// Wrap exposes a Verifier as a codescan.Verifier. Pass the result to
// (*codescan.Adapter).SetVerifier at wiring time.
func Wrap(v *Verifier) codescan.Verifier {
	return wrapped{v: v, model: v.client.Model()}
}

func (w wrapped) Model() string         { return w.model }
func (w wrapped) PromptVersion() string { return PromptVersion }

func (w wrapped) Run(ctx context.Context, repoPath string, in []findings.Finding, store codescan.AssessmentStore) (codescan.VerifyOutcome, error) {
	r, err := w.v.Run(ctx, repoPath, in, store)
	return codescan.VerifyOutcome{
		CostUSD:    r.Budget.SpentUSD,
		Reviewed:   r.Reviewed,
		Unverified: r.Unverified,
		StopNote:   r.Stop.Note(),
	}, err
}
