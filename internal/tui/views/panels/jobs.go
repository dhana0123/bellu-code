package panels

import (
	"fmt"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The Shells and Subagents tabs of the terminal panel (Requirements 21.25,
// 21.27 to 21.29). Both read the Core inventory that the Tasks panel reads
// (GET /api/shell and GET /api/session/{id}/background, through EffLoad), and
// the kill key stops a running shell command with POST /api/shell/{id}/kill.

// The tabs of the panel's tab row.
const (
	topTerminals = iota
	topShells
	topSubagents
	topCount
)

var topNames = [topCount]string{"Terminals", "Shells", "Subagents"}

const (
	// EffShellKill stops a background shell command. Args: shell_id.
	EffShellKill store.EffectKind = "panel_shell_kill"
	jobsReq                       = "jobs"

	// NoShells and NoSubagents are shown by an empty tab.
	NoShells    = "No background shell commands."
	NoSubagents = "No background subagents."
)

// ShellKillResult is the answer of EffShellKill. Err is the Core error message,
// empty when the Core stopped the command.
type ShellKillResult struct {
	dialogs.Msg
	ShellID string
	Err     string
}

// jobsView is the state of the Shells and Subagents tabs.
type jobsView struct {
	session   string
	shells    []api.ShellInfo // the session's commands
	subs      []api.BackgroundChild
	loaded    bool
	loading   bool
	err       string // the load failed
	shellsErr string // the shell list failed while the subagent list loaded
	cursor    [topCount]int
	confirm   string // id of the shell waiting for the kill confirmation
	killing   map[string]bool
	killErr   string // Core message of the last rejected kill
}

func (j *jobsView) rows(top int) int {
	if top == topShells {
		return len(j.shells)
	}
	return len(j.subs)
}

func (j *jobsView) clamp(top int) {
	j.cursor[top] = clamp(j.cursor[top], 0, max(j.rows(top)-1, 0))
}

// apply stores the answer of the inventory request.
func (j *jobsView) apply(d TasksData) {
	j.loaded, j.loading, j.err = true, false, ""
	j.subs = d.Children
	j.shells = j.shells[:0:0]
	for _, s := range d.Shells {
		if s.SessionID == j.session {
			j.shells = append(j.shells, s)
		}
	}
	j.shellsErr = d.ShellsErr
	j.clamp(topShells)
	j.clamp(topSubagents)
	if j.confirm != "" && j.shell(j.confirm) == nil {
		j.confirm = ""
	}
}

func (j *jobsView) shell(id string) *api.ShellInfo {
	for i := range j.shells {
		if j.shells[i].ID == id {
			return &j.shells[i]
		}
	}
	return nil
}

// age formats the time since a start given in unix milliseconds.
func age(now time.Time, startedMS int64) string {
	if startedMS <= 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(startedMS))
	switch {
	case d < 0:
		d = 0
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

func shellLine(s api.ShellInfo, now time.Time) string {
	status := s.Status
	if s.ExitCode != nil {
		status += fmt.Sprintf(" (exit %d)", *s.ExitCode)
	}
	line := fmt.Sprintf("%-8s  %s", status, oneLine(s.Command))
	if a := age(now, s.Started); a != "" {
		line += "  " + a
	}
	return line
}

// lines draws the list of the tab in w columns; h is the room it has.
func (t *Terminal) jobLines(w, h int) []string {
	j := &t.jobs
	top := t.top
	var out []string
	add := func(s string) { out = append(out, fit(s, w)) }
	switch {
	case j.loading && !j.loaded:
		add("Loading…")
	case j.err != "":
		add(t.paint("error", "! "+j.err))
		add("r reload")
	default:
		n := j.rows(top)
		if n == 0 {
			add(map[int]string{topShells: NoShells, topSubagents: NoSubagents}[top])
		}
		start := 0
		if j.cursor[top] >= h-2 {
			start = j.cursor[top] - (h - 3)
		}
		for i := start; i < n && len(out) < max(h-2, 1); i++ {
			var text string
			if top == topShells {
				text = shellLine(j.shells[i], t.now())
				if j.killing[j.shells[i].ID] {
					text += "  stopping…"
				}
			} else {
				c := j.subs[i]
				text = fmt.Sprintf("%-8s  %s  session %s", "running", c.Agent, c.SessionID)
			}
			mark := "  "
			if i == j.cursor[top] {
				mark = "> "
			}
			line := fit(mark+text, w)
			if i == j.cursor[top] {
				line = t.focus(line)
			}
			out = append(out, line)
		}
		if j.shellsErr != "" && top == topShells {
			add(t.paint("error", "! could not load the shell commands: "+j.shellsErr))
		}
	}
	if j.killErr != "" && top == topShells {
		add(t.paint("error", "! "+j.killErr))
	}
	if top == topShells && j.confirm != "" {
		if s := j.shell(j.confirm); s != nil {
			add(t.paint("warning", "Kill "+oneLine(s.Command)+"?  y confirm  any other key cancel"))
		}
	}
	return out
}

// request asks the app for the inventory.
func (t *Terminal) requestJobs() {
	t.jobs.loading = true
	t.effect(EffLoad, "panel", string(KindTasks), "session_id", t.set.session, "project_id", "", "req", jobsReq)
}

// switchTop selects a tab of the tab row. The first visit of Shells or
// Subagents reads the inventory.
func (t *Terminal) switchTop(top int) {
	t.top = clamp(top, 0, topCount-1)
	if t.top != topTerminals && !t.jobs.loaded && !t.jobs.loading {
		t.requestJobs()
	}
}

// jobKey handles a key on the Shells or Subagents tab while the list has the
// focus.
func (t *Terminal) jobKey(k dialogs.Key) dialogs.Result {
	j := &t.jobs
	if j.confirm != "" {
		id := j.confirm
		j.confirm = ""
		if k.Is("y") || k.Is("enter") {
			if j.killing == nil {
				j.killing = map[string]bool{}
			}
			j.killing[id] = true
			j.killErr = ""
			t.effect(EffShellKill, "shell_id", id)
		}
		return dialogs.Result{}
	}
	top := t.top
	switch {
	case k.Cancel():
		t.top = topTerminals
	case k.Is("up"), k.Is("k"):
		j.cursor[top]--
	case k.Is("down"), k.Is("j"):
		j.cursor[top]++
	case k.Is("pgup"):
		j.cursor[top] -= 10
	case k.Is("pgdn"):
		j.cursor[top] += 10
	case k.Is("home"):
		j.cursor[top] = 0
	case k.Is("end"):
		j.cursor[top] = j.rows(top) - 1
	case k.Is("r"):
		t.requestJobs()
	case k.Is("x"), k.Is("delete"):
		if top == topShells && j.cursor[top] < len(j.shells) {
			if s := j.shells[j.cursor[top]]; s.Status == "running" && !j.killing[s.ID] {
				j.confirm = s.ID
			}
		}
	case k.Is("enter"):
		if top == topShells && j.cursor[top] < len(j.shells) {
			sh := j.shells[j.cursor[top]]
			t.em.Msgs = append(t.em.Msgs, store.DialogOpened{Dialog: store.DialogState{
				Kind: dialogs.KindShellOutput, Args: map[string]string{"id": sh.ID, "command": sh.Command}}})
			return dialogs.Result{}
		}
		if top == topSubagents && j.cursor[top] < len(j.subs) {
			c := j.subs[j.cursor[top]]
			t.em.Msgs = append(t.em.Msgs, store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: c.SessionID}})
			return dialogs.Result{Done: true}
		}
	}
	j.clamp(top)
	return dialogs.Result{}
}

// updateJobs handles the answers of the inventory request and of a kill.
func (t *Terminal) updateJobs(msg any) {
	j := &t.jobs
	switch v := msg.(type) {
	case Loaded:
		if v.Panel != KindTasks || v.SessionID != t.set.session || v.Req != jobsReq {
			return
		}
		if d, ok := v.Data.(TasksData); ok {
			j.apply(d)
		}
	case Failed:
		if v.Panel != KindTasks || v.SessionID != t.set.session || v.Req != jobsReq {
			return
		}
		j.loading, j.err = false, "Could not load the background tasks: "+v.Err
	case ShellKillResult:
		delete(j.killing, v.ShellID)
		if v.Err != "" {
			// The app shows the Core message in an error toast; the shell stays listed.
			j.killErr = v.Err
			return
		}
		j.killErr = ""
		t.requestJobs() // show the updated status
	}
}
