package codescan

import (
	"context"
	"os"
)

// Status is the code scanner section of the health and status report.
type Status struct {
	// BinaryFound reports whether the Foxguard binary was located.
	BinaryFound bool `json:"foxguard_binary_found"`
	// Version is the Foxguard version, or "unknown" when it cannot be
	// determined (including when the binary is missing).
	Version string `json:"foxguard_version"`
	// VerifierEnabled reports the code_scan verifier flag.
	VerifierEnabled bool `json:"verifier_enabled"`
	// ProviderConfigured reports whether the Verifier has an LLM provider.
	ProviderConfigured bool `json:"verifier_provider_configured"`
}

// Status builds the status report. A missing binary or an unknown version
// never causes an error; the remaining fields are always filled in.
// providerConfigured is supplied by the caller that owns the LLM wiring.
func (a *Adapter) Status(ctx context.Context, providerConfigured bool) Status {
	s := Status{
		Version:            "unknown",
		VerifierEnabled:    a.opts.VerifierEnabled,
		ProviderConfigured: providerConfigured,
	}
	bin, err := a.runner.Locate()
	if err != nil {
		return s
	}
	s.BinaryFound = true
	dir, _ := os.Getwd()
	if v := a.runner.observeVersion(ctx, bin, dir); v != "" {
		s.Version = v
	}
	return s
}
