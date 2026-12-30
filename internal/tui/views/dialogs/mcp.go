package dialogs

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindMCP is the dialog kind of the MCP server list.
const KindMCP store.DialogKind = "mcp"

// EffLoadMCP asks the app to load the MCP servers (no arguments). The result
// is MCPLoaded.
const EffLoadMCP store.EffectKind = "dlg_load_mcp"

// MCPServer is one row of the MCP list. Auth is "none", "required" or
// "authorized" as the Core reports it.
type MCPServer struct {
	Name   string
	Status string
	Tools  int
	Error  string
	Auth   string
}

// MCPLoaded is the result of EffLoadMCP.
type MCPLoaded struct {
	dlgMsg
	Servers []MCPServer
	Err     string
}

// MCPList lists the MCP servers with their status in Theme_Tokens and toggles
// a server with the toggle key (Requirements 21.62 to 21.64).
type MCPList struct {
	emitter
	list       pickList
	sty        style
	servers    []MCPServer
	connecting map[string]bool
	rowErrs    map[string]string
	loading    bool
	err        string
	selectName string // server to put the cursor on when the list loads (Requirement 21.160)
}

// Select puts the cursor on the server name once the list is loaded, or at
// once when it is. An unknown name changes nothing.
func (d *MCPList) Select(name string) {
	d.selectName = name
	d.list.moveTo(name)
}

// NewMCPList creates the list in the dark palette and asks the app to load it.
func NewMCPList() *MCPList { return NewMCPListFor(store.State{}) }

// NewMCPListFor creates the list with the theme mode of the state and asks the
// app to load it.
func NewMCPListFor(st store.State) *MCPList {
	d := &MCPList{loading: true, sty: styleOf(st), connecting: map[string]bool{}, rowErrs: map[string]string{}}
	d.list.Empty = "No MCP servers"
	d.effect(EffLoadMCP)
	return d
}

func (d *MCPList) rebuild() {
	rows := make([]listRow, 0, len(d.servers))
	for _, s := range d.servers {
		shown := s
		if d.connecting[s.Name] {
			shown.Status = mcpConnecting
		}
		row := listRow{ID: s.Name, Title: s.Name, Hint: d.mcpHint(shown), Mark: s.Status == mcpConnected}
		if e := d.rowErrs[s.Name]; e != "" {
			row.Title += "  " + d.rowError(s.Name)
		} else if s.Error != "" && s.Status == mcpFailed {
			row.Title += "  " + d.sty.paint(tokError, s.Error)
		}
		rows = append(rows, row)
	}
	d.list.setRows(rows)
}

// Update implements Updater.
func (d *MCPList) Update(msg any) Result {
	switch v := msg.(type) {
	case MCPLoaded:
		d.loading, d.err = false, v.Err
		d.servers = v.Servers
		d.rebuild()
		if d.selectName != "" {
			d.list.moveTo(d.selectName)
			d.selectName = ""
		}
	case MCPToggled:
		delete(d.connecting, v.Name)
		if v.Err != "" {
			// The row keeps its previous status and shows the Core message.
			d.rowErrs[v.Name] = v.Err
		} else {
			delete(d.rowErrs, v.Name)
			for i := range d.servers {
				if d.servers[i].Name == v.Name {
					d.servers[i] = v.Server
				}
			}
		}
		d.rebuild()
	}
	return Result{}
}

func (d *MCPList) toggle() {
	r, ok := d.list.cur()
	if !ok || d.connecting[r.ID] {
		return
	}
	for _, s := range d.servers {
		if s.Name != r.ID {
			continue
		}
		op := MCPToggleOp(s)
		if op == "" {
			return
		}
		d.connecting[s.Name] = true
		delete(d.rowErrs, s.Name)
		d.effect(EffMCPToggle, "name", s.Name, "op", op)
		d.rebuild()
	}
}

// Key implements Dialog.
func (d *MCPList) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"):
		return Result{Done: true}
	case k.Is(KeyMCPToggle):
		d.toggle()
	case k.Is("ctrl+r"):
		d.loading, d.err = true, ""
		d.effect(EffLoadMCP)
	default:
		d.list.key(k)
	}
	return Result{}
}

// Render implements Dialog.
func (d *MCPList) Render(w, h int) []string {
	body := d.list.lines(w, h-2)
	switch {
	case d.loading:
		body = append([]string{fit("  Loading...", w)}, body...)
	case d.err != "":
		body = append([]string{fit(d.sty.errLine(d.err+" (ctrl+r retry)"), w)}, body...)
	}
	return frame("MCP servers", body, "tab connect/disconnect  ctrl+r reload  esc close", w, h)
}
