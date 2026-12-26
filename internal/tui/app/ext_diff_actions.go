package app

import "github.com/dhana0123/bellu-code/internal/tui/keys"

// The Diff_Viewer actions are run by the Diff_Viewer view (views/panels,
// registered as page `diff` by views/routes), except keys.ActDiffOpen, whose
// handler views/routes registers with RegisterHandlers. The Session_View does
// not handle them, so they go in KeyMachineActions. This package cannot
// import views/routes, so the actions are listed here for the handler check.
func init() {
	KeyMachineActions = append(KeyMachineActions,
		keys.ActDiffOpen, keys.ActDiffHunkNext, keys.ActDiffHunkPrev, keys.ActDiffFileNext, keys.ActDiffFilePrev,
		keys.ActDiffDown, keys.ActDiffUp, keys.ActDiffPageDown, keys.ActDiffPageUp, keys.ActDiffHalfDown,
		keys.ActDiffHalfUp, keys.ActDiffFirst, keys.ActDiffLast, keys.ActDiffToggleView, keys.ActDiffToggleTree,
		keys.ActDiffSingle, keys.ActDiffSource, keys.ActDiffFullscreen, keys.ActDiffMark, keys.ActDiffReload,
		keys.ActDiffHelp, keys.ActDiffClose)
}
