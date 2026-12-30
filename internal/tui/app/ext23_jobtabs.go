package app

import (
	"context"
	"errors"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// The Composer_Job_Tabs (Requirements 22.51 to 22.53). The row is drawn by
// views/session; this file runs the action, the keys while the row is open and
// the Core calls. It uses the operations of the Core as they are:
// GET /api/session/{id}/background, GET /api/shell, POST /api/shell/{id}/kill
// and POST /api/session/{id}/interrupt.

// EffJobShellKill stops a shell command from the Shells tab. Args: session_id,
// shell_id.
const EffJobShellKill store.EffectKind = "panel.jobs.kill"

// JobKilled is the answer of EffJobShellKill.
type JobKilled struct {
	Session string
	ShellID string
	Err     string
}

type jobsLoader interface {
	Jobs(ctx context.Context, sessionID string) (api.JobsData, error)
}

type jobInterrupter interface {
	Interrupt(ctx context.Context, sessionID string) error
}

func init() {
	RegisterHandlers(map[keys.Action]Handler{keys.ActJobsShow: showJobs})
	RegisterMsgHandler("jobtabs", -500, jobTabsMessage)
	RegisterEffect(panels.EffJobsLoad, jobsLoad)
	RegisterEffect(panels.EffJobInterrupt, jobInterrupt)
	RegisterEffect(EffJobShellKill, jobShellKill)
}

// showJobs opens or closes the row of the session on screen.
func showJobs(m *Model, env Env, _ keys.Action) Outcome {
	if env.State.Route.Kind != store.RouteSession {
		return toast21(m, store.ToastInfo, "Open a session first.")
	}
	_, load := panels.ToggleJobTabs(env.State.Route.SessionID)
	if load.Kind == "" {
		return Outcome{}
	}
	return Outcome{Effects: []store.Effect{load}}
}

func jobsReload(session string) store.Effect {
	var eff store.Effect
	panels.UpdateJobTabs(session, func(s *panels.JobTabsState) {
		s.Req++
		eff = store.NewEffect(panels.EffJobsLoad, "session_id", session, "req", strconv.Itoa(s.Req))
	})
	return eff
}

func jobsOpen(m *Model) (string, bool) {
	if len(m.live) > 0 || m.st.Route.Kind != store.RouteSession || m.mach.IsArmed() || m.mach.IsPending() {
		return "", false
	}
	id := m.st.Route.SessionID
	return id, panels.JobTabsOf(id).Open
}

func jobTabsMessage(m *Model, env Env, msg any) (Outcome, bool) {
	switch v := msg.(type) {
	case tea.KeyPressMsg:
		id, open := jobsOpen(m)
		if !open {
			return Outcome{}, false
		}
		st := panels.JobTabsOf(id)
		view := panels.BuildJobs(st, env.State.Sessions[id], id, env.Now)
		res := panels.HandleJobKey(id, view, toKey(v))
		if !res.Consumed {
			return Outcome{}, false
		}
		return jobOp(m, env, id, res), true
	case panels.JobsLoaded:
		panels.ApplyJobsLoaded(v, env.State.Sessions[v.Session])
		return Outcome{}, true
	case panels.JobInterrupted:
		return jobDone(v.Session, v.ChildID, v.Err, "Could not interrupt the subagent: "), true
	case JobKilled:
		return jobDone(v.Session, v.ShellID, v.Err, "Could not stop the shell command: "), true
	}
	return Outcome{}, false
}

// jobDone clears the pending mark of an item and reloads the lists.
func jobDone(session, id, errText, prefix string) Outcome {
	panels.UpdateJobTabs(session, func(s *panels.JobTabsState) {
		delete(s.Pending, id)
		s.Notice = ""
		if errText != "" {
			s.Notice = prefix + errText
		}
	})
	if !panels.JobTabsOf(session).Open {
		return Outcome{}
	}
	return Outcome{Effects: []store.Effect{jobsReload(session)}}
}

func jobOp(m *Model, env Env, session string, r panels.JobKeyResult) Outcome {
	switch r.Op {
	case panels.JobOpOpen:
		return jobOpen(session, r)
	case panels.JobOpInterrupt:
		return Outcome{Effects: []store.Effect{store.NewEffect(panels.EffJobInterrupt,
			"session_id", session, "child_id", r.Item.ID)}}
	case panels.JobOpKill:
		return Outcome{Effects: []store.Effect{store.NewEffect(EffJobShellKill,
			"session_id", session, "shell_id", r.Item.ID)}}
	}
	return Outcome{}
}

func jobOpen(session string, r panels.JobKeyResult) Outcome {
	switch r.Tab {
	case panels.JobSubagents:
		return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: r.Item.ID}}}}
	case panels.JobShells:
		return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindShellOutput,
			Args: map[string]string{"id": r.Item.ID, "command": r.Item.Title}}}}}
	case panels.JobJobs:
		if r.Item.Dialog != nil {
			return Outcome{Msgs: []any{store.DialogOpened{Dialog: *r.Item.Dialog}}}
		}
	case panels.JobTerminals:
		i, err := strconv.Atoi(r.Item.ID)
		if err == nil && panels.SelectTerminalTab(session, i) {
			return Outcome{Msgs: []any{openTerminal}}
		}
	}
	return Outcome{}
}

func jobsLoad(ctx context.Context, r *Runner, e store.Effect) []any {
	session := e.Args["session_id"]
	req, _ := strconv.Atoi(e.Args["req"])
	l, ok := r.API.(jobsLoader)
	if !ok {
		return []any{panels.JobsLoaded{Session: session, Req: req, Err: "the job lists are not available in this build"}}
	}
	cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
	defer cancel()
	data, err := l.Jobs(cctx, session)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{panels.JobsLoaded{Session: session, Req: req, Err: dialogs.Redact(err.Error())}}
	}
	return []any{panels.JobsLoaded{Session: session, Req: req, Data: data}}
}

func jobInterrupt(ctx context.Context, r *Runner, e store.Effect) []any {
	res := panels.JobInterrupted{Session: e.Args["session_id"], ChildID: e.Args["child_id"]}
	i, ok := r.API.(jobInterrupter)
	var err error
	if !ok {
		err = errors.New("interrupting a subagent is not available in this build")
	} else {
		cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
		defer cancel()
		err = i.Interrupt(cctx, res.ChildID)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		res.Err = dialogs.Redact(err.Error())
	}
	return []any{res}
}

func jobShellKill(ctx context.Context, r *Runner, e store.Effect) []any {
	res := JobKilled{Session: e.Args["session_id"], ShellID: e.Args["shell_id"]}
	k, ok := r.API.(shellKiller)
	var err error
	if !ok {
		err = errors.New("stopping shell commands is not available in this build")
	} else {
		cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
		defer cancel()
		err = k.ShellKill(cctx, res.ShellID)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		res.Err = dialogs.Redact(err.Error())
	}
	return []any{res}
}
