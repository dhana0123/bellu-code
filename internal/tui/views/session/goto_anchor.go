package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Notices of the Timeline actions of Requirements 21.81 to 21.89.
const (
	// MessageNotFound is shown when the Anchor is not in the Timeline.
	MessageNotFound = "Message not found"
	// NoErrorToGo and NoRequestToGo are shown when there is no row to go to.
	NoErrorToGo   = "No error in this session."
	NoRequestToGo = "No open request in this session."
	// NoParent is shown by Back to parent in a session without a parent.
	NoParent = "This session has no parent."
	// NoShellRecord is shown when no shell command of the session has a shell
	// record. Only background commands keep one.
	NoShellRecord = "No shell record to show. Only commands that ran in the background keep their output."
)

// timelineAction runs the Timeline actions of task 22.7.
func (v *View) timelineAction(env app.Env, id string, s *sessState, a keys.Action) (app.Outcome, bool) {
	switch a {
	case keys.ActJumpLastUser:
		if i, ok := timeline.LastUserRow(s.rows); ok {
			v.goToAnchor(s, timeline.RowAnchor(s.rows[i]))
		}
		return app.Outcome{}, true
	case keys.ActGoToError:
		anchor, ok := timeline.LastErrorAnchor(s.rows)
		if !ok {
			return app.Outcome{Msgs: []any{toast(store.ToastInfo, NoErrorToGo, env)}}, true
		}
		return v.goToAnchorOutcome(env, s, anchor), true
	case keys.ActGoToRequest:
		anchor, ok := v.requestAnchor(env, id, s)
		if !ok {
			return app.Outcome{Msgs: []any{toast(store.ToastInfo, NoRequestToGo, env)}}, true
		}
		return v.goToAnchorOutcome(env, s, anchor), true
	case keys.ActBackToParent:
		return v.backToParent(env, id), true
	case keys.ActShellOutput:
		return v.shellOutput(env, id, s), true
	}
	return app.Outcome{}, false
}

// goToAnchor expands the groups that hold the Anchor and scrolls so its row is
// the first visible row. It reports false, changing nothing, when the Anchor
// is not in the Timeline (Requirement 21.81).
func (v *View) goToAnchor(s *sessState, anchor string) bool {
	if s.layout == nil {
		return false
	}
	exp, sc, ok := timeline.GoTo(s.layout, s.rows, s.expand, s.scroll, anchor, max(s.viewport, 1))
	if !ok {
		return false
	}
	s.expand, s.scroll, s.jumpAnchor = exp, sc, ""
	return true
}

// goToAnchorOutcome is goToAnchor with the `Message not found` toast.
func (v *View) goToAnchorOutcome(env app.Env, s *sessState, anchor string) app.Outcome {
	if v.goToAnchor(s, anchor) {
		return app.Outcome{}
	}
	return app.Outcome{Msgs: []any{toast(store.ToastInfo, MessageNotFound, env)}}
}

// GoToAnchor is the entry point for other views: it asks the Timeline of the
// session to go to the Anchor as soon as its rows are laid out.
func (v *View) GoToAnchor(sessionID, anchor string) { v.sess(sessionID).jumpAnchor = anchor }

// applyPendingAnchor goes to the pending Anchor once the rows hold it, or else
// to the row of the pending `Go to error` or `Go to request` action (a toast
// button). While the session still loads the target stays pending; after the
// load it is dropped when it does not exist.
func (v *View) applyPendingAnchor(env app.Env, id string, ss *store.SessionState, s *sessState) {
	cands := []string{s.jumpAnchor}
	switch s.jumpAction {
	case keys.ActGoToError:
		if a, ok := timeline.LastErrorAnchor(s.rows); ok {
			cands = append(cands, a)
		}
	case keys.ActGoToRequest:
		if a, ok := v.requestAnchor(env, id, s); ok {
			cands = append(cands, a)
		}
	}
	for _, a := range cands {
		if a != "" && v.goToAnchor(s, a) {
			s.jumpAction = ""
			return
		}
	}
	if ss != nil && ss.Loading != store.LoadLoading && ss.Loading != store.LoadNone {
		s.jumpAnchor, s.jumpAction = "", ""
	}
}

// requestAnchor finds the row of the open request: the tool call a question
// belongs to, or the call that waits for the permission reply.
func (v *View) requestAnchor(env app.Env, id string, s *sessState) (string, bool) {
	ap := v.active(env.State, id)
	if ap.q != nil {
		if a, ok := timeline.RequestAnchor(s.rows, ap.q.CallID); ok {
			return a, true
		}
	}
	if ap.perm == nil && ap.q == nil {
		return "", false
	}
	for i := len(s.rows) - 1; i >= 0; i-- {
		r := s.rows[i]
		for j := len(r.Parts) - 1; j >= 0; j-- {
			if t, ok := r.Parts[j].Tool(); ok && t.Status == "awaiting_permission" {
				return timeline.AnchorID(r.Parts[j].MessageID, r.Parts[j].ID), true
			}
		}
	}
	return "", false
}

// parentOf returns the parent session of a child session.
func parentOf(st store.State, id string) string {
	if ss := st.Sessions[id]; ss != nil && ss.Meta.ParentID != "" {
		return ss.Meta.ParentID
	}
	for _, x := range st.SessionList {
		if x.ID == id {
			return x.ParentID
		}
	}
	return ""
}

// SubagentAnchor returns the Anchor of the subagent row of the parent session
// that started the child session, "" when the parent holds none.
func SubagentAnchor(parent *store.SessionState, child string) string {
	if parent == nil {
		return ""
	}
	for _, m := range parent.OrderedMessages() {
		for _, ps := range m.Parts {
			if tv, ok := tools.ViewOf(ps.Part); ok && tools.Canonical(tv.Tool) == "subagent" && tv.ChildSession == child {
				return timeline.AnchorID(m.Meta.ID, ps.Part.ID)
			}
		}
	}
	return ""
}

// backToParent opens the parent session at the row of the subagent that made
// the open session (Requirement 21.89).
func (v *View) backToParent(env app.Env, id string) app.Outcome {
	parent := parentOf(env.State, id)
	if parent == "" {
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, NoParent, env)}}
	}
	if anchor := SubagentAnchor(env.State.Sessions[parent], id); anchor != "" {
		v.GoToAnchor(parent, anchor)
	}
	return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: parent}}}}
}

// shellID is the id of the shell record of a shell tool call: background
// commands carry it in the part metadata.
func shellID(tv tools.ToolView) string {
	for _, k := range []string{"shellID", "shell_id", "shellId"} {
		if s, _ := tv.Metadata[k].(string); s != "" {
			return s
		}
	}
	return ""
}

// shellOutput opens the Shell_Output_Dialog for the shell command of the
// selected message, or else the last shell command of the session that has a
// shell record (task 22.6 gives the dialog; nothing else opens it from the
// Timeline).
func (v *View) shellOutput(env app.Env, id string, s *sessState) app.Outcome {
	ss := env.State.Sessions[id]
	if ss == nil {
		return app.Outcome{Msgs: []any{toast(store.ToastInfo, NoShellRecord, env)}}
	}
	msgs := ss.OrderedMessages()
	if s.selected >= 0 && s.selected < len(msgs) {
		msgs = msgs[s.selected : s.selected+1]
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		parts := msgs[i].Parts
		for j := len(parts) - 1; j >= 0; j-- {
			tv, ok := tools.ViewOf(parts[j].Part)
			if !ok || tools.Canonical(tv.Tool) != "shell" || shellID(tv) == "" {
				continue
			}
			cmd, _ := tv.Input["command"].(string)
			return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{
				Kind: dialogs.KindShellOutput, Args: map[string]string{"id": shellID(tv), "command": cmd}}}}}
		}
	}
	return app.Outcome{Msgs: []any{toast(store.ToastInfo, NoShellRecord, env)}}
}
