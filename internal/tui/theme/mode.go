package theme

import (
	"context"
	"fmt"
	"time"
)

// BackgroundTimeout is how long the TUI waits for a terminal background
// report before using the dark palette.
const BackgroundTimeout = time.Second

// ConfigKeyMode is the Core configuration key holding the theme mode. The
// Web_App writes the same key.
const ConfigKeyMode = "theme.mode"

// Setting is the user's theme mode choice.
type Setting string

const (
	SettingLight  Setting = "light"
	SettingDark   Setting = "dark"
	SettingSystem Setting = "system"
)

// ParseSetting validates a configuration value.
func ParseSetting(s string) (Setting, error) {
	switch Setting(s) {
	case SettingLight, SettingDark, SettingSystem:
		return Setting(s), nil
	}
	return "", fmt.Errorf("theme: invalid mode %q (want light, dark or system)", s)
}

// ConfigPatcher writes one Core configuration value.
type ConfigPatcher interface {
	PatchConfig(ctx context.Context, key string, value any) error
}

// NotSavedError reports that the mode was applied but could not be persisted.
type NotSavedError struct {
	Mode Setting
	Err  error
}

func (e *NotSavedError) Error() string {
	return fmt.Sprintf("mode was not saved: %v", e.Err)
}

func (e *NotSavedError) Unwrap() error { return e.Err }

// BackgroundMode classifies a terminal background color as light or dark by
// relative luminance.
func BackgroundMode(bg RGB) Mode {
	// Rec. 601 luma scaled to 0..255000.
	l := 299*int(bg.R) + 587*int(bg.G) + 114*int(bg.B)
	if l >= 128*1000 {
		return Light
	}
	return Dark
}

// ModeState tracks the selected setting and the terminal background report.
// It has no goroutines or timers: the shell calls ReportBackground when the
// terminal answers and Expire after BackgroundTimeout.
type ModeState struct {
	setting  Setting
	reported Mode
	hasRep   bool
	expired  bool
}

// NewModeState starts with the given setting (system when empty or invalid).
func NewModeState(s Setting) *ModeState {
	if _, err := ParseSetting(string(s)); err != nil {
		s = SettingSystem
	}
	return &ModeState{setting: s}
}

// Setting returns the current setting.
func (s *ModeState) Setting() Setting { return s.setting }

// ReportBackground records the terminal's background report.
func (s *ModeState) ReportBackground(bg RGB) {
	s.reported, s.hasRep = BackgroundMode(bg), true
}

// Expire marks the report wait as over.
func (s *ModeState) Expire() { s.expired = true }

// Waiting reports whether the TUI still waits for a background report.
func (s *ModeState) Waiting() bool { return !s.hasRep && !s.expired }

// Effective returns the palette mode to render with. `system` follows the
// terminal report and is dark when none has arrived.
func (s *ModeState) Effective() Mode {
	switch s.setting {
	case SettingLight:
		return Light
	case SettingDark:
		return Dark
	}
	if s.hasRep {
		return s.reported
	}
	return Dark
}

// Apply sets the mode without persisting it, for values read from the Core
// configuration (including changes made by the Web_App while running).
func (s *ModeState) Apply(value string) error {
	v, err := ParseSetting(value)
	if err != nil {
		return err
	}
	s.setting = v
	return nil
}

// Select applies a mode chosen in the theme Dialog and persists it. The mode
// stays applied when saving fails; the returned *NotSavedError is for display.
func (s *ModeState) Select(ctx context.Context, v Setting, p ConfigPatcher) error {
	if _, err := ParseSetting(string(v)); err != nil {
		return err
	}
	s.setting = v
	if p == nil {
		return &NotSavedError{Mode: v, Err: fmt.Errorf("no configuration client")}
	}
	if err := p.PatchConfig(ctx, ConfigKeyMode, string(v)); err != nil {
		return &NotSavedError{Mode: v, Err: err}
	}
	return nil
}
