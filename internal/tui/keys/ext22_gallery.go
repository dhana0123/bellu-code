package keys

import "sync"

// ActViewMedia opens the Media_Gallery of the session (Requirement 22.18). The
// Command_Palette lists it as disabled while the session has no attachment
// (Requirement 22.20).
const ActViewMedia Action = "session.view_media"

func init() {
	RegisterGroup("gallery22", []ExtAction{
		{ID: ActViewMedia, Title: "View media", Ctx: CtxSession, Key: "<leader>ctrl+e"},
	})
}

// dynDisabled holds the actions the Command_Palette lists but cannot run. The
// app sets it from the session state, as SetHidden does for a preference.
var dynDisabled = struct {
	mu sync.RWMutex
	m  map[Action]bool
}{m: map[Action]bool{}}

// SetDisabled marks a as listed but not runnable in the Command_Palette.
func SetDisabled(a Action, disabled bool) {
	dynDisabled.mu.Lock()
	dynDisabled.m[a] = disabled
	dynDisabled.mu.Unlock()
}

// Disabled reports whether the Command_Palette lists a as disabled.
func Disabled(a Action) bool {
	dynDisabled.mu.RLock()
	defer dynDisabled.mu.RUnlock()
	return dynDisabled.m[a]
}
