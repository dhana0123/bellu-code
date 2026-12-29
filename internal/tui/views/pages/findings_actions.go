package pages

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	homeview "github.com/dhana0123/bellu-code/internal/tui/views/home"
)

// findingAct is one action of a finding, as in the Web_App row menu: Fix with
// Bellu Code, Ignore, Close and Complete (or their reverse).
type findingAct struct {
	key, label, glyph string
	status            string // the status it sets; "" for Fix
}

// Keys of the finding actions.
const (
	keyFix      = "x"
	keyIgnore   = "i"
	keyClose    = "o"
	keyComplete = "d"
)

// findingActs are the actions of f.
func findingActs(f api.Finding) []findingAct {
	// toggle sets status on, or back to open when the finding already has it.
	toggle := func(key, on, label, glyph, undo string) findingAct {
		if f.Status == on {
			return findingAct{key: key, label: undo, glyph: "○", status: "open"}
		}
		return findingAct{key: key, label: label, glyph: glyph, status: on}
	}
	return []findingAct{
		{key: keyFix, label: "Fix with Bellu Code", glyph: "✦"},
		toggle(keyIgnore, "ignored", "Ignore", "⊘", "Stop ignoring"),
		toggle(keyClose, "resolved", "Close", "●", "Reopen"),
		toggle(keyComplete, "completed", "Complete", "✓", "Reopen"),
	}
}

// runAct runs the action with key on the selected finding.
func (v *Findings) runAct(env app.Env, key string) app.Outcome {
	f, ok := v.findingByID(v.selectedID())
	if !ok {
		v.setNote("Select a finding first.", false)
		return app.Outcome{}
	}
	for _, a := range findingActs(f) {
		if a.key != key {
			continue
		}
		if a.status == "" {
			return v.fix(env, f)
		}
		if needsReason(a.status) {
			return app.Outcome{Msgs: []any{openInput(app.PageFindings, "reason:"+a.status, reasonTitle(a.status), "", f.ID)}}
		}
		return v.changeStatus(env, f.ID, a.status)
	}
	return app.Outcome{}
}

// fix starts a Secure Build session whose first message asks the agent to fix
// the finding, with the prompt of the Web_App.
func (v *Findings) fix(env app.Env, f api.Finding) app.Outcome {
	m := env.State.Selection
	v.setNote("Starting a session to fix "+ShortFindingID(f.ID)+"...", false)
	return app.Outcome{Effects: []store.Effect{store.NewEffect(homeview.EffStart, "text", FixPrompt(f), "agent", "build",
		"provider_id", m.Model.ProviderID, "model_id", m.Model.ModelID, "effort", m.Effort)}}
}

// FixPrompt is the first message of the session that Fix starts.
func FixPrompt(f api.Finding) string {
	lines := []string{
		"Fix this security finding in this project.",
		"",
		"Finding: " + f.Title,
		"Severity: " + f.Severity,
		"Rule: " + f.RuleID,
		"Type: " + f.Type + " (" + f.Category + ")",
	}
	if f.File != "" {
		lines = append(lines, "Location: "+findingWhere(f))
	}
	if d := strings.TrimSpace(f.Description); d != "" {
		lines = append(lines, "", "Description:", d)
	}
	if r := findingRemediation(f); r != "" {
		lines = append(lines, "", "Remediation:", r)
	}
	if len(f.Evidence) > 0 {
		lines = append(lines, "", "Evidence:")
		for _, e := range f.Evidence {
			ref := e.Ref
			if e.Line > 0 {
				ref += ":" + strconv.Itoa(e.Line)
			}
			lines = append(lines, "- "+e.Kind+": "+ref)
			if ex := strings.TrimSpace(e.Excerpt); ex != "" {
				lines = append(lines, "  ```")
				for _, l := range strings.Split(ex, "\n") {
					lines = append(lines, "  "+l)
				}
				lines = append(lines, "  ```")
			}
		}
	}
	lines = append(lines, "",
		"Read the code at the location and confirm the issue. Make the smallest change that removes the vulnerability "+
			"without changing intended behavior, then explain what you changed. If it is a false positive, say why and "+
			"change nothing.")
	return strings.Join(lines, "\n")
}

// needsReason reports whether the Core asks for a reason with a status:
// ignoring a finding or accepting its risk.
func needsReason(status string) bool { return status == "ignored" || status == "accepted_risk" }

func reasonTitle(status string) string {
	if status == "accepted_risk" {
		return "Why is this risk accepted?"
	}
	return "Why ignore this finding?"
}
