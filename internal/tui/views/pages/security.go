package pages

// severities in display order.
var severities = []string{"critical", "high", "medium", "low", "info"}

// Empty messages of the security pages (Requirement 10.9). The Findings, BOM
// and Scanners pages are in findings_filter.go, bom_tabs.go and
// scanners_actions.go.
const (
	EmptyFindings = "No findings exist."
	EmptyBOM      = "No BOM entries exist."
	EmptyScanners = "No scanner projects exist."
)
