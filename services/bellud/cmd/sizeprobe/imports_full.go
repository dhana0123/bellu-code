//go:build sizeprobe && !sizebase

package main

import (
	"github.com/anchore/grype/grype"
	"github.com/anchore/syft/syft"
	opa "github.com/open-policy-agent/opa/v1/rego"
)

// imports references real entry points of the scanner libraries bellud still
// links, so the linker keeps the reachable cataloging, matching and evaluation
// code, not just package init. trivy and gitleaks left with the misconfig and
// secretscan adapters (task 21.34).
func imports() int {
	fns := []any{
		syft.CreateSBOM,
		grype.LoadVulnerabilityDB,
		opa.New,
	}
	return len(fns) + osvCount()
}
