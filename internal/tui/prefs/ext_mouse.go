package prefs

import "errors"

// KeyScrollAcceleration is the `tui.scroll_acceleration` preference
// (Requirement 21.94).
const KeyScrollAcceleration = "scroll_acceleration"

func init() {
	RegisterExt(Key{
		Name: KeyScrollAcceleration, Env: "BELLU_TUI_SCROLL_ACCELERATION", Kind: KindBool, Default: false,
		Doc: "Scroll the Timeline and dialog lists faster while the wheel keeps turning.",
	})
}

// ScrollAcceleration reports tui.scroll_acceleration.
func (p Prefs) ScrollAcceleration() bool { return p.Bool(KeyScrollAcceleration) }

// softError is returned by an apply function that applied its value and has
// something to report. Load keeps the value and records the message as a
// Warning.
type softError struct{ msg string }

func (e *softError) Error() string { return e.msg }

func isSoft(err error) bool {
	var se *softError
	return errors.As(err, &se)
}
