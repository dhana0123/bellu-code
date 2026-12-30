package prefs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// Section is the name of the configuration section that holds TUI preferences.
const Section = "tui"

// SaveTimeout bounds a preference write (Requirement 15.8).
const SaveTimeout = 10 * time.Second

// ErrNotSaved is returned when a preference write fails or times out.
var ErrNotSaved = errors.New("preference was not saved")

// Prefs mirrors the `tui` configuration section.
type Prefs struct {
	Theme           string
	ThemeMode       string // light | dark | system
	Keybindings     map[string][]string
	Leader          string
	Mouse           bool
	ScrollSpeed     int    // 1..20
	DiffLayout      string // unified | split
	ToolOutputLines int    // 1..1000
	Timestamps      bool
	Thinking        bool
	// TerminalTitle enables terminal title updates (Requirement 20.41).
	TerminalTitle bool
	Notifications map[string]bool
	// Ext holds the values of the keys added with RegisterExt. Read it with
	// the typed getters Bool, Int, Float and String.
	Ext map[string]any
}

// Warning describes an ignored configuration or environment value.
type Warning struct {
	Key     string
	Message string
}

func (w Warning) String() string { return w.Key + ": " + w.Message }

// Default returns the built-in preferences.
func Default() Prefs {
	return Prefs{
		Theme:           "bellu",
		ThemeMode:       "system",
		Keybindings:     map[string][]string{},
		Leader:          "ctrl+x",
		Mouse:           true,
		ScrollSpeed:     3,
		DiffLayout:      "unified",
		ToolOutputLines: 50,
		Timestamps:      false,
		Thinking:        true,
		TerminalTitle:   true,
		Notifications:   map[string]bool{},
		Ext:             extDefaults(),
	}
}

type keyDef struct {
	key string
	env string
	// parse validates a raw value (from config or env text) and applies it.
	apply func(p *Prefs, v any) error
}

var keyDefs = []keyDef{
	{"theme", "BELLU_TUI_THEME", func(p *Prefs, v any) error {
		s, err := asString(v)
		if err != nil {
			return err
		}
		if strings.TrimSpace(s) == "" {
			return errors.New("must be a non-empty theme name")
		}
		p.Theme = s
		return nil
	}},
	{"theme_mode", "BELLU_TUI_THEME_MODE", func(p *Prefs, v any) error {
		s, err := asEnum(v, "light", "dark", "system", "auto")
		if s == "auto" {
			s = "system" // `auto` is the second spelling of `system` (Requirement 21.106)
		}
		p.ThemeMode = orKeep(p.ThemeMode, s, err)
		return err
	}},
	{"keybindings", "", func(p *Prefs, v any) error {
		m, err := asKeybindings(v)
		if err != nil && !isSoft(err) {
			return err
		}
		p.Keybindings = m
		return err // nil, or a soft error that Load reports after applying m
	}},
	{"leader", "BELLU_TUI_LEADER", func(p *Prefs, v any) error {
		s, err := asString(v)
		if err != nil {
			return err
		}
		if s == "" || strings.ContainsAny(s, " \t\n") {
			return errors.New("must be exactly one key chord")
		}
		p.Leader = s
		return nil
	}},
	{"mouse", "BELLU_TUI_MOUSE", func(p *Prefs, v any) error {
		b, err := asBool(v)
		if err == nil {
			p.Mouse = b
		}
		return err
	}},
	{"scroll_speed", "BELLU_TUI_SCROLL_SPEED", func(p *Prefs, v any) error {
		n, err := asIntRange(v, 1, 20)
		if err == nil {
			p.ScrollSpeed = n
		}
		return err
	}},
	{"diff_layout", "BELLU_TUI_DIFF_LAYOUT", func(p *Prefs, v any) error {
		s, err := asEnum(v, "unified", "split")
		p.DiffLayout = orKeep(p.DiffLayout, s, err)
		return err
	}},
	{"tool_output_lines", "BELLU_TUI_TOOL_OUTPUT_LINES", func(p *Prefs, v any) error {
		n, err := asIntRange(v, 1, 1000)
		if err == nil {
			p.ToolOutputLines = n
		}
		return err
	}},
	{"timestamps", "BELLU_TUI_TIMESTAMPS", func(p *Prefs, v any) error {
		b, err := asBool(v)
		if err == nil {
			p.Timestamps = b
		}
		return err
	}},
	{"thinking", "BELLU_TUI_THINKING", func(p *Prefs, v any) error {
		b, err := asBool(v)
		if err == nil {
			p.Thinking = b
		}
		return err
	}},
	{"terminal_title", "BELLU_TUI_TERMINAL_TITLE", func(p *Prefs, v any) error {
		b, err := asBool(v)
		if err == nil {
			p.TerminalTitle = b
		}
		return err
	}},
	{"notifications", "", func(p *Prefs, v any) error {
		m, err := asBoolMap(v)
		if err != nil {
			return err
		}
		p.Notifications = m
		return nil
	}},
}

// Parse reads the `tui` section without environment overrides.
func Parse(section map[string]any) (Prefs, []Warning) {
	return Load(section, nil)
}

// Load applies precedence per key: environment, then the config section, then
// the default. getenv may be nil. Invalid values at one level are ignored with
// a warning and the next lower level is used.
func Load(section map[string]any, getenv func(string) string) (Prefs, []Warning) {
	p := Default()
	var warns []Warning
	known := map[string]bool{}
	for _, d := range keyDefs {
		known[d.key] = true
		if d.env != "" && getenv != nil {
			if raw := getenv(d.env); raw != "" {
				trial := p
				if err := d.apply(&trial, envValue(raw)); err == nil {
					p = trial
					continue
				} else {
					warns = append(warns, Warning{d.env, "ignored: " + err.Error()})
				}
			}
		}
		if v, ok := section[d.key]; ok {
			trial := p
			if err := d.apply(&trial, v); err != nil {
				if isSoft(err) { // applied, with entries ignored
					p = trial
					warns = append(warns, Warning{d.key, err.Error()})
				} else {
					warns = append(warns, Warning{d.key, "ignored: " + err.Error()})
				}
			} else {
				p = trial
			}
		}
	}
	warns = append(warns, loadExt(&p, section, getenv, known)...)
	var unknown []string
	for k := range section {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		warns = append(warns, Warning{k, "unknown key ignored"})
	}
	return p, warns
}

// Marshal returns the `tui` section for p. It is the inverse of Parse on valid values.
func Marshal(p Prefs) map[string]any {
	kb := map[string]any{}
	for k, v := range p.Keybindings {
		kb[k] = append([]string{}, v...) // an empty list stays a list: the action is unbound
	}
	nt := map[string]any{}
	for k, v := range p.Notifications {
		nt[k] = v
	}
	out := map[string]any{
		"theme":             p.Theme,
		"theme_mode":        p.ThemeMode,
		"keybindings":       kb,
		"leader":            p.Leader,
		"mouse":             p.Mouse,
		"scroll_speed":      p.ScrollSpeed,
		"diff_layout":       p.DiffLayout,
		"tool_output_lines": p.ToolOutputLines,
		"timestamps":        p.Timestamps,
		"thinking":          p.Thinking,
		"terminal_title":    p.TerminalTitle,
		"notifications":     nt,
	}
	marshalExt(p, out)
	return out
}

// Patcher writes a partial configuration object through the Core config endpoint.
type Patcher interface {
	PatchConfig(ctx context.Context, patch map[string]any) error
}

// Save writes the given keys (a subset of Marshal's output) under the `tui`
// section. It fails with ErrNotSaved on any error or after SaveTimeout.
func Save(ctx context.Context, w Patcher, keys map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, SaveTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.PatchConfig(ctx, map[string]any{Section: keys}) }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%w: %v", ErrNotSaved, err)
		}
		return nil
	case <-ctx.Done():
		return ErrNotSaved
	}
}

func orKeep(old, v string, err error) string {
	if err != nil {
		return old
	}
	return v
}

func asString(v any) (string, error) {
	if e, ok := v.(envValue); ok {
		return string(e), nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("expected a string, got %T", v)
	}
	return s, nil
}

func asEnum(v any, allowed ...string) (string, error) {
	s, err := asString(v)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", fmt.Errorf("%q is not one of %s", s, strings.Join(allowed, ", "))
}

// envValue marks text that came from an environment variable, which may be
// converted from text; configuration values must already have the right type.
type envValue string

func asBool(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case envValue:
		switch strings.ToLower(string(t)) {
		case "true", "1", "on", "yes":
			return true, nil
		case "false", "0", "off", "no":
			return false, nil
		}
		return false, fmt.Errorf("%q is not a boolean", t)
	}
	return false, fmt.Errorf("expected a boolean, got %T", v)
}

func asIntRange(v any, lo, hi int) (int, error) {
	var n int
	switch t := v.(type) {
	case int:
		n = t
	case int64:
		n = int(t)
	case float64:
		if t != math.Trunc(t) || math.IsInf(t, 0) || math.IsNaN(t) {
			return 0, errors.New("expected an integer")
		}
		if t < float64(lo) || t > float64(hi) {
			return 0, fmt.Errorf("%v is outside %d..%d", t, lo, hi)
		}
		n = int(t)
	case envValue:
		i, err := strconv.Atoi(strings.TrimSpace(string(t)))
		if err != nil {
			return 0, fmt.Errorf("%q is not an integer", t)
		}
		n = i
	default:
		return 0, fmt.Errorf("expected an integer, got %T", v)
	}
	if n < lo || n > hi {
		return 0, fmt.Errorf("%d is outside %d..%d", n, lo, hi)
	}
	return n, nil
}

// asKeybindings reads the keybindings mapping. Each value is a binding in one
// of the forms of keys.ParseBinding, including the forms that unbind an action.
// An entry that uses the release event is skipped and reported through a soft
// error that comes with the valid rest of the mapping (Requirement 21.97).
func asKeybindings(v any) (map[string][]string, error) {
	raw, ok := v.(map[string]any)
	if !ok {
		if m, ok2 := v.(map[string][]string); ok2 {
			raw = map[string]any{}
			for k, s := range m {
				raw[k] = s
			}
		} else {
			return nil, fmt.Errorf("expected a mapping, got %T", v)
		}
	}
	names := make([]string, 0, len(raw))
	for a := range raw {
		names = append(names, a)
	}
	sort.Strings(names)
	out := make(map[string][]string, len(raw))
	var notes []string
	for _, action := range names {
		seqs, err := keys.ParseBinding(raw[action])
		var rel *keys.ReleaseEventError
		if errors.As(err, &rel) {
			notes = append(notes, action+": "+rel.Error())
			if len(seqs) == 0 {
				continue // keep the default
			}
		} else if err != nil {
			return nil, fmt.Errorf("%s: %v", action, err)
		}
		out[action] = append([]string{}, seqs...)
	}
	if len(notes) > 0 {
		return out, &softError{msg: strings.Join(notes, "; ")}
	}
	return out, nil
}

func asBoolMap(v any) (map[string]bool, error) {
	if m, ok := v.(map[string]bool); ok {
		out := make(map[string]bool, len(m))
		for k, b := range m {
			out[k] = b
		}
		return out, nil
	}
	raw, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected a mapping, got %T", v)
	}
	out := make(map[string]bool, len(raw))
	for k, e := range raw {
		b, ok := e.(bool)
		if !ok {
			return nil, fmt.Errorf("%s: expected a boolean, got %T", k, e)
		}
		out[k] = b
	}
	return out, nil
}
