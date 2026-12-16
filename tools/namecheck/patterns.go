package main

// Rule is one case-insensitive pattern applied to every path and every
// UTF-8 file content, except at the paths in Exempt.
type Rule struct {
	Name    string
	Pattern string // literal text, matched case-insensitively
}

// ExemptPaths are the exact repository paths the Name_Check does not scan.
var ExemptPaths = []string{
	"internal/core/migrate/legacynames/legacynames.go",
	"docs/dependency-report.md",
	"tools/namecheck/patterns.go",
	"tools/namecheck/reference-deps.txt",
}

// CoreRules are the Forbidden_Identifier patterns. "opencode" also covers
// opencode.ai, models.opencode.ai, @opencode-ai/*, .opencode, opencode.json(c)
// and OPENCODE_ names; the other entries keep the report names specific.
var CoreRules = []Rule{
	{Name: "opencode", Pattern: "opencode"},
	{Name: "OPENCODE_", Pattern: "OPENCODE_"},
	{Name: "github.com/anomalyco/opencode", Pattern: "github.com/anomalyco/opencode"},
}
