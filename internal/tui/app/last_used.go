package app

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// LastUsed is the agent and model the user last picked, kept between runs so a
// new session starts with them rather than the Core default.
type LastUsed struct {
	Agent  string          `json:"agent,omitempty"`
	Model  wire.ModelRef   `json:"model"`
	Effort string          `json:"effort,omitempty"`
	Recent []wire.ModelRef `json:"recent,omitempty"`
}

// lastUsedOf reads the last used choice of a state.
func lastUsedOf(st *store.State) LastUsed {
	return LastUsed{Agent: st.ActiveAgent, Model: st.Selection.Model, Effort: st.Selection.Effort,
		Recent: append([]wire.ModelRef(nil), st.Recent...)}
}

func sameLastUsed(a, b LastUsed) bool {
	if a.Agent != b.Agent || a.Model != b.Model || a.Effort != b.Effort || len(a.Recent) != len(b.Recent) {
		return false
	}
	for i := range a.Recent {
		if a.Recent[i] != b.Recent[i] {
			return false
		}
	}
	return true
}

// ApplyLastUsed puts a saved choice in a state: the agent, and the model with
// its effort when no model is chosen yet. A flag of the launch (--agent,
// --model) set before it wins.
func ApplyLastUsed(st *store.State, l LastUsed) {
	if st.ActiveAgent == "" && l.Agent != "" {
		st.ActiveAgent = l.Agent
	}
	if st.Selection.Model == (wire.ModelRef{}) && l.Model != (wire.ModelRef{}) {
		st.Selection = store.ModelSelection{Model: l.Model, Effort: l.Effort}
	}
	if len(st.Recent) == 0 && len(l.Recent) > 0 {
		st.Recent = append([]wire.ModelRef(nil), l.Recent...)
	}
}

// noteLastUsed calls Options.OnLastUsed when the agent or the model changed.
func (m *Model) noteLastUsed() {
	if m.onLastUsed == nil {
		return
	}
	// With no model picked, the model the open session runs with is the one
	// last used, so a new session starts with it rather than "Default".
	if m.st.Selection.Model == (wire.ModelRef{}) && m.st.Route.Kind == store.RouteSession {
		if ss := m.st.Sessions[m.st.Route.SessionID]; ss != nil && ss.Meta.Model != nil && ss.Meta.Model.ModelID != "" {
			m.st.Selection.Model = *ss.Meta.Model
		}
	}
	cur := lastUsedOf(&m.st)
	if m.lastUsedSeen && sameLastUsed(cur, m.lastUsed) {
		return
	}
	m.lastUsed, m.lastUsedSeen = cur, true
	m.onLastUsed(cur)
}
