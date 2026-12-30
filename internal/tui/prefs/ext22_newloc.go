package prefs

// Preference of task 23.10 (Requirements 22.68, 22.69).
const (
	// KeyNewSessionLocation is `tui.new_session_location`: where a new session
	// starts.
	KeyNewSessionLocation = "new_session_location"
)

// Values of `tui.new_session_location`.
const (
	// NewLocationLaunch starts a new session in the project folder.
	NewLocationLaunch = "launch"
	// NewLocationInherit starts a new session in the worktree of the session it
	// was opened from.
	NewLocationInherit = "inherit"
)

func init() {
	RegisterExt(Key{
		Name: KeyNewSessionLocation, Env: "BELLU_TUI_NEW_SESSION_LOCATION", Kind: KindString,
		Default: NewLocationLaunch, Enum: []string{NewLocationLaunch, NewLocationInherit},
		Doc: "Where a new session starts: launch uses the project folder, inherit uses the worktree of the current session.",
	})
}

// NewSessionLocation returns tui.new_session_location: launch or inherit.
func (p Prefs) NewSessionLocation() string {
	if p.String(KeyNewSessionLocation) == NewLocationInherit {
		return NewLocationInherit
	}
	return NewLocationLaunch
}

// NewLocation returns the directory a new session is moved to after it was
// created: current exactly when mode is `inherit`, current is not empty and
// current differs from projectDir; the empty value otherwise, which leaves the
// session in the project folder (Requirements 22.68, 22.69).
func NewLocation(mode, projectDir, current string) string {
	if mode != NewLocationInherit || current == "" || sameFolder(current, projectDir) {
		return ""
	}
	return current
}

func sameFolder(a, b string) bool {
	trim := func(s string) string {
		for len(s) > 1 && (s[len(s)-1] == '/' || s[len(s)-1] == '\\') {
			s = s[:len(s)-1]
		}
		return s
	}
	return trim(a) == trim(b)
}
