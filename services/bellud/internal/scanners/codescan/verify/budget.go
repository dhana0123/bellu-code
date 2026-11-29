// Package verify implements the AI verification pass of the code scanner.
package verify

import (
	"fmt"
	"sync"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/codescan"
)

// StopReason names the limit that stopped a verification job.
type StopReason string

// Stop reasons recorded in the job record (Requirement 10.10).
const (
	StopNone     StopReason = ""
	StopCost     StopReason = "cost"
	StopTokens   StopReason = "tokens"
	StopFindings StopReason = "findings"
	StopTime     StopReason = "time"
)

// Note returns the job note for the stop reason.
func (r StopReason) Note() string {
	switch r {
	case StopCost:
		return "budget exhausted: cost limit reached"
	case StopTokens:
		return "budget exhausted: token limit reached"
	case StopFindings:
		return "findings limit reached"
	case StopTime:
		return "budget exhausted: wall-clock limit reached"
	}
	return ""
}

// Prices are the configured per-token prices in US dollars.
type Prices struct {
	InputPerToken  float64
	OutputPerToken float64
}

// Cost returns the cost of the given token counts.
func (p Prices) Cost(in, out int64) float64 {
	return float64(in)*p.InputPerToken + float64(out)*p.OutputPerToken
}

// BudgetReport is the budget state for the job record.
type BudgetReport struct {
	SpentUSD         float64
	InputTokens      int64
	OutputTokens     int64
	FindingsReviewed int
	Elapsed          time.Duration
	Stopped          StopReason
}

// Budget tracks spending against the Verification_Budget. It checks the
// worst-case cost before a call starts and adds actual usage after it.
// It is safe for concurrent use.
type Budget struct {
	mu       sync.Mutex
	limits   codescan.Budget
	prices   Prices
	now      func() time.Time
	start    time.Time
	spent    float64
	in, out  int64
	reviewed int
	stopped  StopReason
}

// NewBudget starts a budget clock. A nil now uses time.Now.
func NewBudget(limits codescan.Budget, prices Prices, now func() time.Time) *Budget {
	if now == nil {
		now = time.Now
	}
	return &Budget{limits: limits, prices: prices, now: now, start: now()}
}

func (b *Budget) stop(r StopReason) StopReason {
	if b.stopped == StopNone {
		b.stopped = r
	}
	return b.stopped
}

// CheckFinding reports whether another finding may be reviewed. A non-empty
// reason means the job must stop reviewing (Requirements 10.4, 10.7).
func (b *Budget) CheckFinding() StopReason {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped != StopNone {
		return b.stopped
	}
	if r := b.exhausted(); r != StopNone {
		return b.stop(r)
	}
	if b.reviewed >= b.limits.MaxFindingsChecked {
		return b.stop(StopFindings)
	}
	return StopNone
}

// exhausted checks the limits already reached. Caller holds the lock.
func (b *Budget) exhausted() StopReason {
	switch {
	case b.spent >= b.limits.MaxCostUSD:
		return StopCost
	case b.in >= b.limits.MaxInputTokens || b.out >= b.limits.MaxOutputTokens:
		return StopTokens
	case b.now().Sub(b.start) >= b.limits.MaxWallClock:
		return StopTime
	}
	return StopNone
}

// Reserve checks whether a call with inputTokens of input and at most
// maxOutputTokens of output may start. It returns StopNone to proceed. It
// refuses when the worst-case cost would take the running cost above the
// maximum (Requirement 10.5), or the worst-case tokens would pass a token
// limit, or time has run out.
func (b *Budget) Reserve(inputTokens, maxOutputTokens int64) StopReason {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped != StopNone {
		return b.stopped
	}
	if r := b.exhausted(); r != StopNone {
		return b.stop(r)
	}
	if b.spent+b.prices.Cost(inputTokens, maxOutputTokens) > b.limits.MaxCostUSD {
		return b.stop(StopCost)
	}
	if b.in+inputTokens > b.limits.MaxInputTokens || b.out+maxOutputTokens > b.limits.MaxOutputTokens {
		return b.stop(StopTokens)
	}
	return StopNone
}

// Record adds the actual usage reported by the provider after a call
// (Requirement 10.3). Negative counts are treated as zero.
func (b *Budget) Record(inputTokens, outputTokens int64) {
	if inputTokens < 0 {
		inputTokens = 0
	}
	if outputTokens < 0 {
		outputTokens = 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.in += inputTokens
	b.out += outputTokens
	b.spent += b.prices.Cost(inputTokens, outputTokens)
}

// FindingReviewed counts one reviewed finding.
func (b *Budget) FindingReviewed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reviewed++
}

// Stopped returns the stop reason, or StopNone.
func (b *Budget) Stopped() StopReason {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stopped
}

// Report returns the counts for the job record (Requirement 10.10).
func (b *Budget) Report() BudgetReport {
	b.mu.Lock()
	defer b.mu.Unlock()
	return BudgetReport{
		SpentUSD:         b.spent,
		InputTokens:      b.in,
		OutputTokens:     b.out,
		FindingsReviewed: b.reviewed,
		Elapsed:          b.now().Sub(b.start),
		Stopped:          b.stopped,
	}
}

// String formats the report for logs.
func (r BudgetReport) String() string {
	return fmt.Sprintf("cost=$%.4f in=%d out=%d reviewed=%d elapsed=%s stopped=%q",
		r.SpentUSD, r.InputTokens, r.OutputTokens, r.FindingsReviewed, r.Elapsed, r.Stopped)
}
