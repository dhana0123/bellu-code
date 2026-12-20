package config

import (
	"fmt"
	"strconv"
	"strings"
)

// BelluScanKinds are the scan kinds bellu-scan serves, in the order they are
// registered. All are on by default when a bellu-scan binary resolves. Each has the key scanners.belluscan.<kind>.
var BelluScanKinds = []string{"secret", "code", "sbom", "misconfiguration", "vulnerability", "ai_inventory", "data_classification", "posture"}

// BelluScan holds the scanners.belluscan.* keys.
type BelluScan struct {
	Path string          // scanners.belluscan.path: bellu-scan binary; empty means the bundled copy
	On   map[string]bool // scanners.belluscan.<kind>, only keys that were set; false turns a kind off
}

// Kinds returns the Kinds to register, in BelluScanKinds order. When binaryOK
// (a bellu-scan binary resolves) that is every Kind not set to false; without a
// binary it is none, even for a Kind set to true.
func (c BelluScan) Kinds(binaryOK bool) []string {
	if !binaryOK {
		return nil
	}
	var out []string
	for _, k := range BelluScanKinds {
		if v, set := c.On[k]; !set || v {
			out = append(out, k)
		}
	}
	return out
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
