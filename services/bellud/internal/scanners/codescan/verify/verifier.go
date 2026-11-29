package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/codescan"
)

// AuditEntry records one LLM call. It holds no prompt or code text.
type AuditEntry struct {
	At           time.Time
	FindingID    string
	Model        string
	InputTokens  int64
	OutputTokens int64
	Outcome      string
}

// AssessmentStore saves verified findings and records per-finding errors.
type AssessmentStore interface {
	// Save persists the finding with its Assessment and Verification_State.
	Save(f findings.Finding) error
	// ScannerError records a Scanner_Error_Row.
	ScannerError(input, cause string) error
}

// Metrics receives counters and gauges. Any field may be nil.
type Metrics struct {
	Assessment func(state string) // one call per saved assessment
	CostUSD    func(total float64)
	Audit      func(AuditEntry)
}

// VerifyResult summarises one Run.
type VerifyResult struct {
	Reviewed   int // assessments saved
	Skipped    int // already assessed
	Unverified int // reviewed but left unverified (errors, invalid output, budget)
	Stop       StopReason
	Budget     BudgetReport
}

// Verifier reviews saved findings with the Verifier_Agent.
type Verifier struct {
	client    Client
	prices    Prices
	limits    codescan.Budget
	batchSize int
	stepLimit int
	timeout   time.Duration
	metrics   Metrics
	log       *slog.Logger
	now       func() time.Time
}

// New builds a Verifier. Zero or out-of-range batch (1-100), step (1-100) and
// timeout values fall back to 10, 12 and 60 s.
func New(c Client, opts codescan.Options, prices Prices, m Metrics, log *slog.Logger) *Verifier {
	v := &Verifier{client: c, prices: prices, limits: opts.Budget, batchSize: opts.VerifierBatch,
		stepLimit: opts.VerifierSteps, timeout: opts.VerifierLLMLimit, metrics: m, log: log, now: time.Now}
	if v.batchSize < 1 || v.batchSize > 100 {
		v.batchSize = 10
	}
	if v.stepLimit < 1 || v.stepLimit > 100 {
		v.stepLimit = 12
	}
	if v.timeout <= 0 {
		v.timeout = 60 * time.Second
	}
	if v.log == nil {
		v.log = slog.Default()
	}
	return v
}

var severityRank = map[findings.Severity]int{
	findings.SevCritical: 5, findings.SevHigh: 4, findings.SevMedium: 3, findings.SevLow: 2, findings.SevInfo: 1,
}

// alreadyAssessed reports whether the finding carries a saved Assessment.
func alreadyAssessed(f findings.Finding) bool {
	if len(f.Details) == 0 {
		return false
	}
	var d struct {
		State      string          `json:"verification_state"`
		Assessment json.RawMessage `json:"assessment"`
	}
	if json.Unmarshal(f.Details, &d) != nil {
		return false
	}
	return (d.State != "" && d.State != StateUnverified) || len(d.Assessment) > 0
}

func buildPrompt(f findings.Finding) string {
	s := fmt.Sprintf("rule: %s\ntitle: %s\nseverity: %s\n", f.RuleID, f.Title, f.Severity)
	s += "description: " + f.Description + "\n"
	for _, e := range f.Evidence {
		s += fmt.Sprintf("evidence: %s:%d %s\n", e.Ref, e.Line, e.Excerpt)
	}
	return "Review this finding.\n" + dataBlock("finding", s)
}

// Run reviews the findings in severity-descending, ID-ascending order, in
// batches. Each assessment is saved before the next finding starts, so a
// restart resumes from persisted state. Findings with an Assessment are
// skipped with no LLM call.
func (v *Verifier) Run(ctx context.Context, repoPath string, in []findings.Finding, store AssessmentStore) (VerifyResult, error) {
	tools, err := NewToolset(repoPath)
	if err != nil {
		return VerifyResult{}, err
	}
	budget := NewBudget(v.limits, v.prices, v.now)
	agent := &Agent{client: v.client, tools: tools, budget: budget, stepMax: v.stepLimit,
		timeout: v.timeout, now: v.now, onCall: v.metrics.Audit}

	list := append([]findings.Finding(nil), in...)
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := severityRank[list[i].Severity], severityRank[list[j].Severity]
		if ri != rj {
			return ri > rj
		}
		return list[i].ID < list[j].ID
	})

	var res VerifyResult
	finish := func() (VerifyResult, error) {
		res.Budget = budget.Report()
		res.Stop = res.Budget.Stopped
		v.log.Info("verifier finished", "reviewed", res.Reviewed, "skipped", res.Skipped,
			"unverified", res.Unverified, "budget", res.Budget.String())
		return res, nil
	}
	for start := 0; start < len(list); start += v.batchSize {
		end := min(start+v.batchSize, len(list))
		for _, f := range list[start:end] {
			if ctx.Err() != nil {
				return finish()
			}
			if alreadyAssessed(f) {
				res.Skipped++
				continue
			}
			if budget.CheckFinding() != StopNone {
				return finish()
			}
			a, err := agent.Review(ctx, f.ID, buildPrompt(f))
			var eb errBudget
			switch {
			case errors.As(err, &eb):
				return finish()
			case errors.Is(err, errInvalid):
				res.Unverified++
				budget.FindingReviewed()
				_ = store.ScannerError(f.ID, "verifier: invalid assessment after retry")
				continue
			case err != nil:
				res.Unverified++
				budget.FindingReviewed()
				v.log.Warn("verifier llm call failed", "finding", f.ID)
				continue
			}
			budget.FindingReviewed()
			out, ok, err := ApplyAssessment(f, repoPath, a)
			if err != nil || !ok {
				res.Unverified++
				_ = store.ScannerError(f.ID, "verifier: assessment could not be applied")
				continue
			}
			if err := store.Save(out); err != nil {
				return finish()
			}
			res.Reviewed++
			if v.metrics.Assessment != nil {
				state, _ := StateForVerdict(a.Verdict)
				v.metrics.Assessment(state)
			}
			if v.metrics.CostUSD != nil {
				v.metrics.CostUSD(budget.Report().SpentUSD)
			}
		}
	}
	return finish()
}
