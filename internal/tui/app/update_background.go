package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// The background update check. The TUI looks for a newer release a few seconds
// after it starts and then every updateCheckEvery. The config key `update`
// (disable, notify or auto; auto by default) decides what happens when one is
// found: notify shows the home notice, auto installs it and then shows the notice. The environment
// variable BELLU_DISABLE_AUTOUPDATE=1 turns the check off.
const (
	tagUpdateCheck   = "update-check"
	updateFirstCheck = 5 * time.Second
	updateCheckEvery = 10 * time.Minute
	// effUpdateBG is the effect that runs one background check.
	effUpdateBG = screens.EffCopy + "_update_bg"
	// maxSkippedVersions bounds the versions the TUI remembers as skipped.
	maxSkippedVersions = 100
)

// Update policies of the config key `update`.
const (
	updateDisable = "disable"
	updateNotify  = "notify"
	updateAuto    = "auto"
)

// updateBusy is set while a background check or install runs, so two of them
// never overlap.
var updateBusy atomic.Bool

// bgUpdateResult is the answer of effUpdateBG.
type bgUpdateResult struct {
	Latest    string
	Available bool
	Installed bool // the update was installed by the auto policy
	Stop      bool // no further checks
}

// autoUpdateDisabled reports whether the environment turns the check off.
func autoUpdateDisabled(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv("BELLU_DISABLE_AUTOUPDATE"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// updatePolicy reads the config key `update`. A missing or unknown value gives
// auto. When the config cannot be read the policy is notify, so an unknown
// `disable` is never overridden by an install.
func (sc *screensState) updatePolicy(ctx context.Context) string {
	if sc.cfg == nil {
		return updateAuto
	}
	cfg, err := sc.cfg.Config(ctx)
	if err != nil {
		return updateNotify // the setting is unknown, so install nothing
	}
	var v string
	if raw, set := cfg["update"]; set && json.Unmarshal(raw, &v) != nil {
		return updateNotify
	}
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case updateDisable, updateNotify, updateAuto:
		return v
	}
	return updateAuto
}

// updateBackground runs one background check, and for the auto policy the
// install. It returns a bgUpdateResult, or nothing when the check failed, in
// which case the next timer tries again.
func (sc *screensState) updateBackground(ctx context.Context) []any {
	if !updateBusy.CompareAndSwap(false, true) {
		return []any{bgUpdateResult{}}
	}
	defer updateBusy.Store(false)

	policy := sc.updatePolicy(ctx)
	if policy == updateDisable {
		return []any{bgUpdateResult{Stop: true}}
	}
	p, err := screensExec(ctx, "update", "check")
	if err != nil {
		return []any{bgUpdateResult{}}
	}
	var out []string
	for l := range p.Lines() {
		out = append(out, l)
	}
	code, werr := p.Wait()
	if werr != nil || code != 0 {
		return []any{bgUpdateResult{}}
	}
	_, latest, available, ok := screens.ParseCheck(strings.Join(out, "\n"))
	if !ok || !available {
		return []any{bgUpdateResult{}}
	}
	res := bgUpdateResult{Latest: latest, Available: true}
	if policy != updateAuto || skippedVersion(latest) {
		return []any{res}
	}
	// The Update dialog owns sc.proc while it installs.
	sc.mu.Lock()
	dialogBusy := sc.proc != nil
	sc.mu.Unlock()
	if dialogBusy {
		return []any{res}
	}
	ip, err := screensExec(ctx, "update", "install")
	if err != nil {
		return []any{res}
	}
	for range ip.Lines() {
	}
	if code, werr := ip.Wait(); werr == nil && code == 0 {
		res.Installed, res.Stop = true, true
	}
	return []any{res}
}

// updateResult shows the notice for a background result and schedules the next
// check.
func (m *Model) updateResult(v bgUpdateResult) []store.Effect {
	switch {
	case v.Installed:
		if !updateSkipped.Load() && !skippedVersion(v.Latest) {
			m.st.Update = &store.UpdateBanner{Version: v.Latest, Installed: true}
		}
	case v.Available:
		if m.st.Update == nil && !updateSkipped.Load() && !skippedVersion(v.Latest) {
			m.st.Update = &store.UpdateBanner{Version: v.Latest}
		}
	}
	if v.Stop {
		return nil
	}
	return []store.Effect{timerEffect(tagUpdateCheck, updateCheckEvery)}
}

// ---- skipped versions, kept between runs ----

type skippedFile struct {
	Versions []string `json:"versions"`
}

func skippedStore() *statefiles.Named {
	sbl.mu.Lock()
	files := sbl.files
	sbl.mu.Unlock()
	if files == nil {
		return nil
	}
	return files.Named("update-skipped")
}

// skippedVersion reports whether the user skipped the version in an earlier run.
func skippedVersion(version string) bool {
	n := skippedStore()
	if n == nil {
		return false
	}
	var f skippedFile
	n.Load(&f)
	return slices.Contains(f.Versions, strings.TrimPrefix(version, "v"))
}

// rememberSkipped saves the version as skipped.
func rememberSkipped(version string) {
	version = strings.TrimPrefix(version, "v")
	n := skippedStore()
	if n == nil || version == "" {
		return
	}
	var f skippedFile
	n.Load(&f)
	if slices.Contains(f.Versions, version) {
		return
	}
	f.Versions = append(f.Versions, version)
	if len(f.Versions) > maxSkippedVersions {
		f.Versions = f.Versions[len(f.Versions)-maxSkippedVersions:]
	}
	_ = n.Save(f) // a write failure keeps the value for this run and notifies the store
}
