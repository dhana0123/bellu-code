// Package legacyvalues is the single place that maps pre-rebuild persisted
// values to their current names, so older data stays readable.
package legacyvalues

var methods = map[string]string{
	"graphify_extracted": "code_extracted",
	"graphify_inferred":  "code_inferred",
}

// Method returns the current name for a persisted relation method.
// Values that are not legacy are returned unchanged.
func Method(v string) string {
	if n, ok := methods[v]; ok {
		return n
	}
	return v
}

// LegacyCodeGraphName is the old product name that appears in persisted
// values. The Name_Check imports it so its own sources never spell the name.
const LegacyCodeGraphName = "graphify"
