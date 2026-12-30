package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The Composer_Job_Tabs row (Requirements 22.51 to 22.53). It is a composer row
// hook, so Render and Panes both count it. The state lives in panels
// (JobTabsOf), the keys are handled by the root (app/ext23_jobtabs.go).

func init() {
	panels.CodemodeSource = codemodeJobs
	RegisterComposerRows(jobTabRows)
}

// codemodeJobs lists the running codemode tool parts of a session.
func codemodeJobs(ss *store.SessionState) []panels.JobItem {
	if ss == nil {
		return nil
	}
	var out []panels.JobItem
	for _, m := range ss.OrderedMessages() {
		for _, ps := range m.Parts {
			p := ps.Part
			if p.Type != wire.PartTool {
				continue
			}
			tv, ok := tools.ViewOf(p)
			if !ok || tv.Status != "pending" && tv.Status != "running" {
				continue
			}
			d, ok := tools.CodemodeDialog(p)
			if !ok {
				continue
			}
			code := d.Args["code"]
			for i, r := range code {
				if r == '\n' {
					code = code[:i]
					break
				}
			}
			out = append(out, panels.JobItem{ID: p.ID, Title: "execute", Detail: code, Busy: true, Dialog: &d})
		}
	}
	return out
}

func jobTabRows(v *View, env app.Env, id string, w int) []string {
	if id == "" {
		return nil
	}
	st := panels.JobTabsOf(id)
	if !st.Open {
		return nil
	}
	view := panels.BuildJobs(st, env.State.Sessions[id], id, env.Now)
	tabs, act := panels.JobTabs(view.Counts(), st.Active)
	d := composerui.JobTabsData{Notice: st.Notice}
	switch {
	case st.Err != "":
		d.Empty, d.Notice = "No jobs", st.Err
	case !st.Loaded:
		d.Empty = "Loading jobs"
	default:
		d.Empty = "No jobs"
	}
	for i, t := range tabs {
		d.Tabs = append(d.Tabs, t.Name())
		if t == act {
			d.Active = i
		}
	}
	if len(tabs) > 0 {
		for _, it := range view[act] {
			d.Items = append(d.Items, composerui.JobRow{Title: it.Title, Detail: it.Detail, Busy: it.Busy})
		}
		d.Cursor = min(max(st.Cursor[act], 0), max(len(d.Items)-1, 0))
	}
	return composerui.JobTabsRows(d, w, composerui.NewPainter(v.profile(env)))
}
