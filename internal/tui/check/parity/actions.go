package parity

import (
	"fmt"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	refactions "github.com/dhana0123/bellu-code/internal/tui/parity"
)

// RuleActionCount is the rule of the failure that Check reports when fewer
// reference actions are registered than reference_actions.json lists.
const RuleActionCount = "registered-actions-below-reference"

// ActionCounts returns the number of action names in reference_actions.json and
// the number of them that the keybinding configuration accepts as a Bellu
// action, an alias of one or an unavailable action (Requirement 21.100).
func ActionCounts() (listed, registered int) {
	return len(refactions.ReferenceActions()), keys.RegisteredReferenceCount()
}

// actionFailures fails when fewer actions are registered than listed.
func actionFailures(listed, registered int) []Failure {
	if registered >= listed {
		return nil
	}
	return []Failure{{RowID: "(reference actions)", Rule: fmt.Sprintf("%s: %d registered, %d listed", RuleActionCount, registered, listed)}}
}

// CheckActions runs the action count check on the real registry.
func CheckActions() []Failure { return actionFailures(ActionCounts()) }

// actionsSection is the part of the report that states the action counts.
func actionsSection() string {
	listed, registered := ActionCounts()
	return fmt.Sprintf("\n## Reference actions\n\n"+
		"`internal/tui/parity/reference_actions.json` lists %d action names of the reference TUI. The Bellu keybinding configuration accepts %d of them: "+
		"each is a Bellu action, an alias of one, or an action that answers with the toast `Not available in Bellu Code: <action>` and stays out of the Command_Palette (Requirements 21.98 to 21.100). "+
		"`tuicheck parity` fails when the registered count is lower than the listed count.\n", listed, registered)
}
