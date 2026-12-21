package osv

import "strings"

// ecosystems maps a purl type to the OSV ecosystem name. It is pinned against
// osv_ecosystem in bellu-scan/crates/bellu-scan-vuln/src/engine.rs by a test.
var ecosystems = map[string]string{
	"npm":      "npm",
	"cargo":    "crates.io",
	"pypi":     "PyPI",
	"golang":   "Go",
	"maven":    "Maven",
	"gem":      "RubyGems",
	"nuget":    "NuGet",
	"composer": "Packagist",
}

// Ecosystem returns the OSV ecosystem for a purl type (case-insensitive).
func Ecosystem(purlType string) (string, bool) {
	e, ok := ecosystems[strings.ToLower(purlType)]
	return e, ok
}

// PurlTypes returns a copy of the purl type to ecosystem table.
func PurlTypes() map[string]string {
	out := make(map[string]string, len(ecosystems))
	for k, v := range ecosystems {
		out[k] = v
	}
	return out
}
