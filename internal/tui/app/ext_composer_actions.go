package app

import "github.com/dhana0123/bellu-code/internal/tui/keys"

// The composer actions of task 22.5 are run by the Composer of the Home_View
// and the Session_View, like the other composer actions in ViewActions.
func init() {
	ViewActions = append(ViewActions, keys.ActComposerClear, keys.ActComposerQueue, keys.ActComposerPaste)
}
