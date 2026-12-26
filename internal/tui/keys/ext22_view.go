package keys

import "sync"

// Actions of task 23.6 (Requirements 22.1 to 22.10): Timeline verbosity,
// compaction fold, session scrollbar and scroll on send. The default keys are
// alt chords in the session context that no other action binds: alt+e
// verbosity, alt+s scrollbar, alt+w scroll on send, alt+c compaction fold and
// alt+x activity summary. All are in the Command_Palette, whose title follows
// the current setting (SetTitle).
const (
	// ActVerbosityCycle cycles `tui.verbosity` low, medium, high and saves it.
	ActVerbosityCycle Action = "view.verbosity.cycle"
	// ActToggleScrollbar switches `tui.scrollbar` and saves it.
	ActToggleScrollbar Action = "view.scrollbar.toggle"
	// ActSubmitScrollToggle switches `tui.submit_scroll` between bottom and keep.
	ActSubmitScrollToggle Action = "view.submit_scroll.toggle"
	// ActToggleCompaction folds or unfolds the lowest compaction summary shown.
	ActToggleCompaction Action = "timeline.compaction.toggle"
	// ActToggleActivity expands or collapses the Activity_Summary of the
	// selected message, or the last one in view.
	ActToggleActivity Action = "timeline.activity.toggle"
)

func init() {
	RegisterGroup("view22", []ExtAction{
		{ID: ActVerbosityCycle, Title: "Verbosity: Medium", Ctx: CtxSession, Key: "alt+e"},
		{ID: ActToggleScrollbar, Title: "Show session scrollbar", Ctx: CtxSession, Key: "alt+s"},
		{ID: ActSubmitScrollToggle, Title: "Scroll on send", Ctx: CtxSession, Key: "alt+w"},
		{ID: ActToggleCompaction, Title: "Toggle compaction summary", Ctx: CtxSession, Key: "alt+c"},
		{ID: ActToggleActivity, Title: "Toggle activity summary", Ctx: CtxSession, Key: "alt+x"},
	})
}

var dynTitles = struct {
	mu sync.RWMutex
	m  map[Action]string
}{m: map[Action]string{}}

// SetTitle sets the palette title of an action of this file from the current
// value of its setting, for example `Verbosity: Low`. An empty title restores
// the registry title.
func SetTitle(a Action, title string) {
	dynTitles.mu.Lock()
	defer dynTitles.mu.Unlock()
	if title == "" {
		delete(dynTitles.m, a)
		return
	}
	dynTitles.m[a] = title
}

// dynamicTitle returns the title set with SetTitle.
func dynamicTitle(a Action) (string, bool) {
	dynTitles.mu.RLock()
	defer dynTitles.mu.RUnlock()
	t, ok := dynTitles.m[a]
	return t, ok
}
