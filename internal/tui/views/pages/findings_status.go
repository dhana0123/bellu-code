package pages

import (
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// statusMenu lists the six statuses for the selected finding (Requirement
// 21.125).
func (v *Findings) statusMenu(_ app.Env) app.Outcome {
	id := v.selectedID()
	if id == "" {
		v.setNote("Select a finding first.", false)
		return app.Outcome{}
	}
	if v.status[id] {
		return app.Outcome{} // a change of this finding is in flight
	}
	return app.Outcome{Msgs: []any{openChoose(app.PageFindings, "status-set", "Set status", statusItems(), id)}}
}

// changeStatus sends the status change. The row keeps its status until the
// Core answers, so it never shows a status the Core did not confirm.
func (v *Findings) changeStatus(env app.Env, id, status string) app.Outcome {
	return v.changeStatusReason(env, id, status, "")
}

// changeStatusReason sends the status change with the reason the Core asks
// for when a finding is ignored or its risk accepted.
func (v *Findings) changeStatusReason(_ app.Env, id, status, reason string) app.Outcome {
	for _, f := range v.items {
		if f.ID == id && f.Status == status {
			return app.Outcome{}
		}
	}
	if v.status[id] {
		return app.Outcome{}
	}
	v.status[id] = true
	v.setNote("", false)
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageFindings, "", app.OpFindingStatus,
		"id", id, "status", status, "field", id, "reason", reason)}}
}

// statusResult shows the status the Core returned, or the Core error in an
// error toast with the failed request (Requirements 21.125, 21.129, 21.137).
func (v *Findings) statusResult(env app.Env, m app.PageActionResult) app.Outcome {
	id := m.Field
	delete(v.status, id)
	if m.Err != "" {
		text := m.Err
		if m.Request != "" {
			text += " (" + m.Request + ")"
		}
		v.setNote(text, true)
		return app.Outcome{Msgs: []any{toast(env, store.ToastError, text)}}
	}
	if d, ok := m.Data.(api.Finding); ok {
		for i := range v.items {
			if v.items[i].ID == id {
				v.items[i].Status = d.Status
				if d.LastSeen != "" {
					v.items[i].LastSeen = d.LastSeen
				}
			}
		}
		v.setNote("Status: "+StatusLabel(d.Status), false)
		v.clampSel(len(v.rows()))
	}
	return app.Outcome{}
}
