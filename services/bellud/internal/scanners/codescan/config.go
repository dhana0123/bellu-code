// Package codescan implements the code vulnerability scanner adapter.
package codescan

import (
	"log/slog"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/config"
)

// Options is the validated code_scan.* configuration in the form the runner,
// mapper and verifier consume. No field disables redaction: redaction is
// unconditional.
type Options struct {
	FoxguardPath     string
	FoxguardTimeout  time.Duration
	MaxSARIFBytes    int64
	MaxFileBytes     int64
	MaxFindings      int
	MaxFiles         int
	EnvAllowlist     []string
	Concurrency      int
	VerifierEnabled  bool
	VerifierBatch    int
	VerifierSteps    int
	VerifierLLMLimit time.Duration
	Budget           Budget
}

// Budget holds the verifier spending limits.
type Budget struct {
	MaxCostUSD         float64
	MaxInputTokens     int64
	MaxOutputTokens    int64
	MaxFindingsChecked int
	MaxWallClock       time.Duration
}

// LoadOptions reads the code_scan.* keys through env. Each invalid value is
// logged once with its key and range and replaced by the default. A
// concurrency below 1 or non-integer returns an error.
func LoadOptions(env func(string) (string, bool), log *slog.Logger) (Options, error) {
	if log == nil {
		log = slog.Default()
	}
	c, err := config.LoadCodeScan(env, func(msg string) { log.Warn(msg) })
	if err != nil {
		return Options{}, err
	}
	return FromConfig(c), nil
}

// FromConfig converts a validated config.CodeScan into Options.
func FromConfig(c config.CodeScan) Options {
	return Options{
		FoxguardPath:     c.FoxguardPath,
		FoxguardTimeout:  time.Duration(c.FoxguardTimeoutS) * time.Second,
		MaxSARIFBytes:    c.MaxSARIFBytes,
		MaxFileBytes:     c.MaxFileBytes,
		MaxFindings:      c.MaxFindings,
		MaxFiles:         c.MaxFiles,
		EnvAllowlist:     append([]string(nil), c.EnvAllowlist...),
		Concurrency:      c.Concurrency,
		VerifierEnabled:  c.VerifierEnabled,
		VerifierBatch:    c.VerifierBatchSize,
		VerifierSteps:    c.VerifierStepLimit,
		VerifierLLMLimit: time.Duration(c.VerifierLLMTimeoutS) * time.Second,
		Budget: Budget{
			MaxCostUSD:         c.BudgetMaxCostUSD,
			MaxInputTokens:     c.BudgetMaxInTokens,
			MaxOutputTokens:    c.BudgetMaxOutTokens,
			MaxFindingsChecked: c.BudgetMaxFindings,
			MaxWallClock:       time.Duration(c.BudgetMaxWallClockS) * time.Second,
		},
	}
}
