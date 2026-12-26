package home

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// SetupSteps is the number of first-run steps: provider, intel and project
// (Requirement 21.147).
const SetupSteps = 3

func init() {
	// The Home_View reads the setup status when the program starts and every
	// time the Home_View is shown again.
	app.RegisterStartEffects(func() []store.Effect { return []store.Effect{store.NewEffect(app.EffSetupStatus)} })
}

// setupView is what the Home_View knows of GET /api/setup/status.
type setupView struct {
	loaded bool
	failed bool
	status api.SetupStatus
}

// SetupCount is the number of finished steps the Core reports.
func SetupCount(s api.SetupStatus) int { return s.Done }

// SetupHidden reports whether the setup status is hidden: the Core says setup
// is finished or dismissed (Requirement 21.148).
func SetupHidden(s api.SetupStatus) bool { return s.Finished || s.Dismissed }

// SetupText is the plain text of the setup status: `Setup <done> of 3` and the
// three steps, each marked done or pending.
func SetupText(s api.SetupStatus) string {
	return "Setup " + strconv.Itoa(SetupCount(s)) + " of " + strconv.Itoa(SetupSteps) + "  " + strings.Join(setupStepTexts(s, func(_ bool, t string) string { return t }), "  ")
}

func setupStepTexts(s api.SetupStatus, f func(done bool, text string) string) []string {
	steps := []struct {
		name string
		done bool
	}{{"provider", s.Steps.Provider}, {"intel", s.Steps.Intel}, {"project", s.Steps.Project}}
	out := make([]string, len(steps))
	for i, st := range steps {
		mark := "[ ] "
		if st.done {
			mark = "[x] "
		}
		out[i] = f(st.done, mark+st.name)
	}
	return out
}

// setupMessage handles the messages of the setup status. It reports whether
// msg was one of them.
func (v *View) setupMessage(msg any) (app.Outcome, bool) {
	switch m := msg.(type) {
	case app.SetupLoaded:
		v.setup = setupView{loaded: m.Err == "", failed: m.Err != "", status: m.Status}
		return app.Outcome{}, true
	case app.RouteChange:
		if m.To.Kind == store.RouteHome && m.From.Kind != store.RouteHome {
			return app.Outcome{Effects: []store.Effect{store.NewEffect(app.EffSetupStatus)}}, true
		}
	}
	return app.Outcome{}, false
}

// setupNotice returns the setup row of the Home_View and whether the row of
// 3.12, drawn from the store, is replaced. While the status is unknown nothing
// changes. A failed request shows the 3.12 row without the count, and a status
// the Core marks finished or dismissed shows nothing.
func (v *View) setupNotice(env app.Env) (text string, replaces bool) {
	weak := func(s string) string { return paint(env, v.opts.NoColor, "text-weak", s) }
	switch {
	case v.setup.failed:
		return "Getting started: finish setup " + weak("("+chordAction+")"), true
	case !v.setup.loaded:
		return "", false
	case SetupHidden(v.setup.status):
		return "", true
	}
	steps := setupStepTexts(v.setup.status, func(done bool, t string) string {
		if done {
			return paint(env, v.opts.NoColor, "success", t)
		}
		return weak(t)
	})
	return "Setup " + strconv.Itoa(SetupCount(v.setup.status)) + " of " + strconv.Itoa(SetupSteps) + "  " + strings.Join(steps, "  ") + " " + weak("("+chordAction+")"), true
}
