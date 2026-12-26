package theme

import "strings"

// ModePref is the value of `tui.theme_mode` as the lock dialog sees it.
type ModePref string

// Mode preferences. `system` is the stored spelling of Auto and `auto` is
// accepted as a synonym (Requirement 21.106).
const (
	PrefAuto  ModePref = "auto"
	PrefLight ModePref = "light"
	PrefDark  ModePref = "dark"
)

// ParseModePref normalizes a stored value. An empty value means auto. ok is
// false for any other text.
func ParseModePref(s string) (ModePref, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto", "system":
		return PrefAuto, true
	case "light":
		return PrefLight, true
	case "dark":
		return PrefDark, true
	}
	return PrefAuto, false
}

// ResolveModePref returns the palette mode to use: the preference when it is
// light or dark, otherwise the detected mode (Requirement 21.106). The name
// differs from the palette resolver ResolveMode of this package.
func ResolveModePref(pref string, detected Mode) Mode {
	switch p, _ := ParseModePref(pref); p {
	case PrefLight:
		return Light
	case PrefDark:
		return Dark
	}
	if detected != Light {
		return Dark
	}
	return Light
}

// Locked reports whether the preference fixes the mode, so terminal background
// detection and mode change reports are ignored.
func Locked(pref string) bool {
	p, _ := ParseModePref(pref)
	return p == PrefLight || p == PrefDark
}

// ModeChoice is one row of the lock dialog.
type ModeChoice struct {
	Pref  ModePref
	Title string
	// Stored is the value written to `tui.theme_mode`.
	Stored string
}

// ModeChoices lists the rows of the lock dialog in order.
func ModeChoices() []ModeChoice {
	return []ModeChoice{
		{PrefAuto, "Auto", string(SettingSystem)},
		{PrefLight, "Light", string(SettingLight)},
		{PrefDark, "Dark", string(SettingDark)},
	}
}

// LoadFailureTitle is the title of the error toast that reports a custom theme
// that could not be loaded (Requirement 21.105).
func LoadFailureTitle(name string) string { return "Failed to load theme: " + name }

// LoadFailure is a custom theme that failed to load. The theme dialog lists it
// with the message, and the previous valid theme stays in use.
type LoadFailure struct {
	Name string
	Err  string
}

// Text is the toast text: the title, then the error message.
func (f LoadFailure) Text() string { return LoadFailureTitle(f.Name) + "\n" + f.Err }
