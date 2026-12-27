package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// ReloadTimeout bounds the configuration read of the reload action, so the new
// values apply within 1 second of a Core that answers (Requirement 21.120).
const ReloadTimeout = time.Second

// ReloadResult is the answer to the reload effect: the configuration the Core
// returned, or why it could not be read.
type ReloadResult struct {
	Cfg api.Config
	Err error
}

// loadConfig reads GET /api/config.
func (sc *screensState) loadConfig(ctx context.Context) []any {
	if sc.cfg == nil {
		return []any{ReloadResult{Err: errors.New("no connection to the Core")}}
	}
	ctx, cancel := context.WithTimeout(ctx, ReloadTimeout)
	defer cancel()
	cfg, err := sc.cfg.Config(ctx)
	return []any{ReloadResult{Cfg: cfg, Err: err}}
}

// parseReload turns a configuration into preferences and key bindings. It
// returns an error when the Core's answer or any preference or key binding in
// it is invalid, so that the caller keeps the values in use (Requirement
// 21.121). Conflicting key bindings are reported as warnings and still apply,
// as at start.
func parseReload(cfg api.Config, getenv func(string) string) (p prefs.Prefs, res keys.Resolved, warns []string, err error) {
	section := map[string]any{}
	if raw, ok := cfg[prefs.Section]; ok && len(raw) > 0 {
		if err = json.Unmarshal(raw, &section); err != nil {
			return p, res, nil, fmt.Errorf("the tui section is not an object: %w", err)
		}
	}
	p, pw := prefs.Load(section, getenv)
	for _, w := range pw {
		if strings.HasPrefix(w.Message, "ignored") {
			return p, res, nil, fmt.Errorf("invalid preference %s: %s", w.Key, strings.TrimSpace(strings.TrimPrefix(w.Message, "ignored:")))
		}
	}
	user := map[keys.Action][]string{}
	for name, list := range p.Keybindings {
		user[keys.Action(name)] = list
	}
	if l := p.Leader; l != "" && l != "ctrl+x" {
		if _, set := user[keys.ActLeader]; !set {
			user[keys.ActLeader] = []string{l}
		}
	}
	res, diags := keys.Resolve(keys.Defaults(), user)
	for _, d := range diags {
		if d.Kind == keys.Invalid {
			return p, res, nil, fmt.Errorf("invalid key binding: %s", d.Message)
		}
		warns = append(warns, d.Message)
	}
	return p, res, warns, nil
}

// reloaded applies a ReloadResult: new preferences and key bindings for every
// view, a success toast, or an error toast and no change.
func (m *Model) reloaded(q *queue, r ReloadResult) {
	if r.Err != nil {
		m.toast(q, store.ToastError, store.ErrorToastText("Could not reload the configuration: "+r.Err.Error()))
		return
	}
	p, res, warns, err := parseReload(r.Cfg, m.getenv)
	if err != nil {
		m.toast(q, store.ToastError, store.ErrorToastText("Could not reload the configuration: "+err.Error()))
		return
	}
	m.st.Prefs = p
	m.res = res
	m.mach = keys.NewMachine(res, m.now)
	m.mach.SetTimeout(m.leaderTimeout())
	m.diags = nil
	m.st.Theme.Mode = string(theme.ResolveModePref(p.ThemeMode, m.scr.detectedMode(m.st.Theme.Background)))
	m.applyDisplayPrefs()
	for _, w := range warns {
		m.toast(q, store.ToastWarning, w)
	}
	m.toast(q, store.ToastSuccess, "Configuration reloaded")
}

// detectedMode is the palette mode of the terminal background, dark when it is
// not known.
func (sc *screensState) detectedMode(background string) theme.Mode {
	if c, ok := theme.HexRGB(background); ok {
		return theme.BackgroundMode(c)
	}
	return sc.detected
}
