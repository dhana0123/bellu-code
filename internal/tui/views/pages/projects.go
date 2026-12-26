package pages

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Projects is the Projects page: list, add, remove and switch (Requirement
// 10.8). A remove asks for confirmation and never deletes files.
type Projects struct {
	base
	sec  section
	list []api.Project
	cur  string // project the user switched to; "" follows the Core
}

var (
	_ app.View        = (*Projects)(nil)
	_ app.MessageView = (*Projects)(nil)
)

func (v *Projects) current(p api.Project) bool {
	if v.cur != "" {
		return p.ID == v.cur
	}
	return p.Current
}

func (v *Projects) rows() []line {
	v.sec.name = "Projects"
	out := make([]line, 0, len(v.list))
	for _, p := range v.list {
		mark := "  "
		if v.current(p) {
			mark = "* "
		}
		txt := mark + p.Name + "  " + p.Root
		if p.Missing {
			txt += "  (folder missing)"
		}
		out = append(out, line{Text: txt})
	}
	return out
}

// Render implements app.View.
func (v *Projects) Render(env app.Env, w, h int) []string {
	v.sec.name = "Projects"
	rows := v.rows()
	st := v.sec.lines("r")
	if v.sec.loaded && len(rows) == 0 && len(st) == 0 {
		st = []string{"No projects. Press a to add one."}
	}
	v.clampSel(len(rows))
	return v.frame(env, w, h, nil, rows, st, "a add  d remove  enter switch  r reload  esc back")
}

func (v *Projects) selected() (api.Project, bool) {
	if v.sel < 0 || v.sel >= len(v.list) {
		return api.Project{}, false
	}
	return v.list[v.sel], true
}

// Action implements app.View.
func (v *Projects) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.moveSel(d, len(v.list))
		return app.Outcome{}, true
	}
	if a == keys.ActSubmit {
		return v.switchTo(env), true
	}
	return app.Outcome{}, false
}

func (v *Projects) switchTo(env app.Env) app.Outcome {
	p, ok := v.selected()
	if !ok {
		return app.Outcome{}
	}
	if p.Missing {
		v.setNote("The folder of "+p.Name+" is missing.", true)
		return app.Outcome{}
	}
	v.cur = p.ID
	v.setNote("Current project: "+p.Name, false)
	return app.Outcome{Msgs: []any{app.SwitchProject{ID: p.ID}}}
}

// Key implements app.View.
func (v *Projects) Key(env app.Env, k dialogs.Key) app.Outcome {
	if isEsc(k) {
		return app.Outcome{Msgs: []any{home()}}
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch strings.ToLower(t) {
	case copyKey:
		if out, ok := copyDiagnostics(env, &v.sec); ok {
			return out
		}
	case "r":
		if v.sec.retry() {
			return reload(app.PageProjects, "")
		}
	case "a":
		return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", "Add project", "placeholder", "Absolute folder path",
			"page", app.PageProjects, "op", app.OpProjectAdd, "input", "path")}}
	case "d", "x":
		if p, ok := v.selected(); ok {
			return app.Outcome{Msgs: []any{openDialog(DialogConfirm, "title", "Remove project",
				"message", "Remove \""+p.Name+"\" from Bellu Code?\nFiles on disk are not deleted.",
				"page", app.PageProjects, "op", app.OpProjectDel, "a.id", p.ID)}}
		}
	case "j":
		v.moveSel(1, len(v.list))
	case "k":
		v.moveSel(-1, len(v.list))
	}
	return app.Outcome{}
}

// Message implements app.MessageView.
func (v *Projects) Message(env app.Env, msg any) app.Outcome {
	switch m := msg.(type) {
	case app.PageLoaded:
		if m.Page == app.PageProjects {
			if l, ok := m.Data.([]api.Project); ok {
				v.list = l
				v.sec.done()
				v.clampSel(len(l))
			}
		}
	case app.PageFailed:
		if m.Page == app.PageProjects {
			v.sec.fail(m)
		}
	case app.PageActionResult:
		if m.Page != app.PageProjects {
			break
		}
		if m.Err != "" {
			// The Core rejected the write: show its message, keep the list.
			v.setNote(m.Err, true)
			return app.Outcome{Msgs: []any{toast(env, store.ToastError, m.Err)}}
		}
		if m.Op == app.OpProjectAdd {
			v.setNote("Project added.", false)
		} else {
			v.setNote("Project removed. Files on disk were not deleted.", false)
		}
	}
	return app.Outcome{}
}
