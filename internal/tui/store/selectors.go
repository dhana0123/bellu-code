package store

import "github.com/dhana0123/bellu-code/internal/tui/wire"

// Session returns the state of a session, or nil when it is not loaded.
func (s State) Session(id string) *SessionState { return s.Sessions[id] }

// OpenSession returns the session of the current route, or nil.
func (s State) OpenSession() *SessionState {
	if s.Route.Kind != RouteSession {
		return nil
	}
	return s.Sessions[s.Route.SessionID]
}

// OrderedMessages returns the messages of a session in Core order.
func (ss *SessionState) OrderedMessages() []*MessageState {
	if ss == nil {
		return nil
	}
	out := make([]*MessageState, 0, len(ss.Order))
	for _, id := range ss.Order {
		if m, ok := ss.Messages[id]; ok {
			out = append(out, m)
		}
	}
	return out
}

// PendingCount is the number of pending permission and question requests of a
// session, used for the sidebar badge.
func (s State) PendingCount(sessionID string) int { return s.Pending[sessionID] }

// FirstPermission returns the oldest pending permission request.
func (s State) FirstPermission() (wire.PermissionRequest, bool) {
	if len(s.Prompts.Permissions) == 0 {
		return wire.PermissionRequest{}, false
	}
	return s.Prompts.Permissions[0], true
}

// FirstQuestion returns the oldest pending question request.
func (s State) FirstQuestion() (wire.QuestionRequest, bool) {
	if len(s.Prompts.Questions) == 0 {
		return wire.QuestionRequest{}, false
	}
	return s.Prompts.Questions[0], true
}

// TopDialog returns the dialog that receives keys.
func (s State) TopDialog() (DialogState, bool) {
	if len(s.Dialogs) == 0 {
		return DialogState{}, false
	}
	return s.Dialogs[len(s.Dialogs)-1], true
}

// Connected reports whether the Event_Stream is connected.
func (s State) Connected() bool { return s.Conn == ConnConnected }

// SessionStatus returns the agent state of a session, idle when unknown.
func (s State) SessionStatus(id string) AgentState {
	if ss := s.Sessions[id]; ss != nil && ss.Status != "" {
		return ss.Status
	}
	return AgentIdle
}

// Busy reports whether the session's agent is working or waiting.
func (s State) Busy(id string) bool {
	return s.SessionStatus(id) != AgentIdle && s.SessionStatus(id) != AgentError
}

// ToolPartOf decodes the tool payload of a stored part.
func (p PartState) ToolPartOf() (wire.ToolPart, bool) { return p.Part.Tool() }

// LastError returns the newest error toast.
func (s State) LastError() (Toast, bool) {
	for i := len(s.Toasts) - 1; i >= 0; i-- {
		if s.Toasts[i].Level == ToastError {
			return s.Toasts[i], true
		}
	}
	return Toast{}, false
}

// TokenTotal is the sum of input and output tokens of a session.
func (ss *SessionState) TokenTotal() int64 {
	if ss == nil {
		return 0
	}
	return ss.Meta.TokensInput + ss.Meta.TokensOutput
}

// ContextPercent is the share of the model context limit used by the input
// tokens of a session, clamped to 0..100. It is 0 when the limit is unknown.
func (s State) ContextPercent(sessionID string) int {
	p, _ := s.contextUsage(sessionID)
	return p
}
