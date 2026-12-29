package pages_test

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// Requirement 21.125: every one of the six statuses is sent under its Core name.
func TestExt21FindingStatusSendsEveryCoreStatus(t *testing.T) {
	for label, id := range map[string]string{
		"Open": "open", "In progress": "in_progress", "Resolved": "resolved",
		"Ignored": "ignored", "Accepted risk": "accepted_risk", "Completed": "completed",
	} {
		f := newExt()
		f.findings = sampleFindings()[:1]
		f.findings[0].Status = "in_progress"
		if id == "in_progress" {
			f.findings[0].Status = "open"
		}
		h := rigExt(t, f, nil)
		goTo(h, keys.ActGoFindings)
		key(h, "t")
		typeText(h, label)
		key(h, "enter")
		if id == "ignored" || id == "accepted_risk" {
			// The Core needs a reason for these two; the page asks for it.
			typeText(h, "test fixture")
			key(h, "enter")
		}
		if f.called("SetFindingStatus 1 "+id) != 1 {
			t.Errorf("%s: calls %v", label, f.calls)
		}
	}
}
