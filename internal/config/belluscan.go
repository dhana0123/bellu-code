package config

import (
	"fmt"
	"strconv"
	"strings"
)

// BelluScanKinds are the bellud kinds a bellu-scan adapter can serve, in the
// order they are registered. Each has the key scanners.belluscan.<kind>.
var BelluScanKinds = []string{"secret", "code", "sbom", "misconfiguration", "vulnerability", "ai_inventory", "data_classification", "posture"}

// BelluScanRetiredKinds are the Kinds bellu-scan serves by default. Task 19.1
// retired code and ai_inventory; task 21.34 retired secret (secretscan),
// misconfiguration (misconfig) and posture, whose engines (secrets, iac) reach
// parity in the Benchmark_Suite. sbom is on by default too: project scans run
// only bellu-scan, so without it no SBOM is ever stored and the BOM page stays
// empty. Their keys default to on when a bellu-scan binary resolves
// (Requirement 38.3); scanners.belluscan.sbom=false brings back syft. Every
// other Kind keeps its Legacy_Adapter and stays off unless switched on
// (Requirement 38.1).
var BelluScanRetiredKinds = []string{"secret", "code", "sbom", "misconfiguration", "ai_inventory", "posture"}

// BelluScan holds the scanners.belluscan.* keys.
type BelluScan struct {
	Path string          // scanners.belluscan.path: bellu-scan binary; empty means the bundled copy
	On   map[string]bool // scanners.belluscan.<kind>, only keys that were set
}

// Kinds returns the Kinds to register in BelluScanKinds order: every Kind set
// to true, plus each retired Kind that is not set at all when binaryOK (a
// bellu-scan binary resolves). A retired Kind set to false stays off.
func (c BelluScan) Kinds(binaryOK bool) []string {
	var out []string
	for _, k := range BelluScanKinds {
		v, set := c.On[k]
		if set && v || !set && binaryOK && isRetired(k) {
			out = append(out, k)
		}
	}
	return out
}

func isRetired(kind string) bool {
	for _, k := range BelluScanRetiredKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// LoadBelluScan reads the scanners.belluscan.* keys through env
// (BELLU_SCANNERS_BELLUSCAN_<KIND>).
func LoadBelluScan(env func(string) (string, bool)) (BelluScan, error) {
	c := BelluScan{On: map[string]bool{}}
	get := func(key string) (string, bool) {
		v, _ := env(envName(key))
		v = strings.TrimSpace(v)
		return v, v != ""
	}
	if v, ok := get("scanners.belluscan.path"); ok {
		c.Path = v
	}
	for _, k := range BelluScanKinds {
		if v, ok := get("scanners.belluscan." + k); ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return c, fmt.Errorf("invalid scanners.belluscan.%s %q: want true or false", k, v)
			}
			c.On[k] = b
		}
	}
	return c, nil
}
