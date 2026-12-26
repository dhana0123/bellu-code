package dialogs

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// AgentDialog lists the agents in the order the Core reports them and marks the
// active one (Requirement 6.1). Choosing one closes the dialog with an
// AgentChoice value.
type AgentDialog struct {
	emitter
	list    pickList
	agents  []wire.AgentEntry
	active  string
	loading bool
	err     string
	extra   int
}

// NewAgentDialog creates the dialog from the agents the state holds and asks
// the app to reload them.
func NewAgentDialog(st store.State) *AgentDialog {
	d := &AgentDialog{agents: st.Agents, active: st.ActiveAgent, loading: true}
	d.list.Empty = "No agents match"
	d.rebuild()
	d.effect(EffLoadAgents)
	return d
}

// Selectable reports whether the user can pick the agent: sub-agents and hidden
// agents are only started by other agents.
func Selectable(a wire.AgentEntry) bool { return !a.Hidden && a.Mode != "subagent" }

func (d *AgentDialog) rebuild() {
	var rows []listRow
	for _, a := range d.agents {
		if !Selectable(a) {
			continue
		}
		title := a.Label
		if title == "" {
			title = a.Name
		}
		rows = append(rows, listRow{ID: a.Name, Title: title, Hint: a.Description, Mark: a.Name == d.active,
			Fields: []string{title, a.Name}})
	}
	d.list.setRows(rows)
}

// Names returns the ids of the visible rows in order.
func (d *AgentDialog) Names() []string {
	var out []string
	for _, r := range d.list.visibleRows() {
		out = append(out, r.ID)
	}
	return out
}

// Key implements Dialog.
func (d *AgentDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("ctrl+r"):
		d.loading, d.err = true, ""
		d.effect(EffLoadAgents)
	case k.Is("enter"):
		if r, ok := d.list.cur(); ok {
			return Result{Done: true, Accepted: true, Value: AgentChoice{Name: r.ID}}
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Update implements Updater.
func (d *AgentDialog) Update(msg any) Result {
	switch v := msg.(type) {
	case AgentsLoaded:
		d.loading, d.err, d.agents = false, "", v.Agents
		d.rebuild()
	case AgentsFailed:
		d.loading, d.err = false, v.Err
	}
	return Result{}
}

// Mouse implements MouseHandler.
func (d *AgentDialog) Mouse(m Mouse) Result {
	m.Y -= d.extra
	if r, ok := d.list.mouse(m); ok {
		return Result{Done: true, Accepted: true, Value: AgentChoice{Name: r.ID}}
	}
	return Result{}
}

// Render implements Dialog.
func (d *AgentDialog) Render(w, h int) []string {
	var head []string
	if d.err != "" {
		head = append(head, fit("  ! Could not load agents: "+d.err+" (ctrl+r retry)", w))
	}
	d.extra = len(head)
	body := append(head, d.list.lines(w, h-2-len(head))...)
	return frame("Select agent", body, "enter select  esc cancel", w, h)
}
