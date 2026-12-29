package pages

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// setupPrompts start a chat in which the agent creates a command or an agent,
// like the Web_App's "Create with Bellu Code" actions (the Core has no
// endpoint to create either).
var setupPrompts = map[string]string{
	app.SecCommands: "Help me create a Bellu Code slash command. Ask me what the command should do and what arguments it takes, then write it as .bellu/commands/<name>.md with $ARGUMENTS where the arguments go.",
	app.SecAgents:   "Help me create a Bellu Code subagent. Ask me what job it should do and which tools it needs, then add it under agents in my config with mode subagent, a description and a focused prompt.",
}

// Customize is the Customize page with the tabs All, Plugins, MCPs, Skills,
// Subagents, Rules, Commands and Hooks (Requirements 10.10 and 21.138 to
// 21.142).
type Customize struct {
	base
	tab      int
	secs     map[string]*section
	skills   []api.SkillInfo
	commands []api.CommandInfo
	agents   []wire.AgentEntry
	mcp      []api.MCPStatus
	plugins  []api.PluginStatus
	cfg      api.Config
	refs     []custRef
	edit     *skillEdit
	// authName is the MCP server whose sign-in is running.
	authName   string
	authRounds int

	// Where the last render put the tabs and the rows, for Mouse.
	tabX                 []([2]int)
	tabY, listY, listTop int
}

var (
	_ app.View        = (*Customize)(nil)
	_ app.MessageView = (*Customize)(nil)
)

func (v *Customize) init() {
	v.secs = map[string]*section{}
	names := map[string]string{app.SecSkills: "skills", app.SecCommands: "commands", app.SecAgents: "subagents",
		app.SecMCP: "MCP servers", app.SecPlugins: "plugins", app.SecRules: "rules"}
	for _, id := range customizeSections {
		v.secs[id] = &section{name: "Customize " + names[id]}
	}
}

func check(on bool) string {
	if on {
		return "[x] "
	}
	return "[ ] "
}

// Render implements app.View.
func (v *Customize) Render(env app.Env, w, h int) []string {
	rows := v.rows()
	st := v.statusLines()
	if v.allLoaded() && len(st) == 0 && countSelectable(rows) == 0 && (customizeTabs[v.tab].kind != kindRules || len(RulePaths(v.cfg)) == 0) {
		st = []string{v.emptyText()}
	}
	v.clampSel(len(rows))
	if len(rows) > 0 && rows[v.sel].Head {
		v.sel = selectable(rows, v.sel, 1)
	}
	nc := v.opts.NoColor
	head := pageHeading(env, nc, "Customize", "Extend the agent with your own tools, knowledge and automation.", w)
	// The tabs, as pills: the open one on the brand fill.
	rule := head[len(head)-1]
	head = head[:len(head)-1]
	tabRow, x := " ", 1
	v.tabX = v.tabX[:0]
	for i, t := range customizeTabs {
		label := " " + t.label + " "
		cell := drawSegs(env, nc, []seg{{text: label, tok: tokWeak}}, render.Width(label), i == v.tab)
		v.tabX = append(v.tabX, [2]int{x, x + render.Width(label)})
		tabRow += cell + " "
		x += render.Width(label) + 1
	}
	head = append(head, "", render.Truncate(tabRow, w), rule)
	v.tabY = len(head) - 2
	foot := v.pageFoot(env, w, st, v.hint())
	room := max(h-len(head)-len(foot), 1)
	list, top := styledList(env, nc, rows, v.sel, w, room, false)
	v.listY, v.listTop = len(head), top
	out := append(head, list...)
	for len(out) < h-len(foot) {
		out = append(out, "")
	}
	out = append(out, foot...)
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// Mouse implements app.MouseView: a click on a tab opens it, a click on a
// row selects it and a second click toggles it; the wheel moves the
// selection.
func (v *Customize) Mouse(_ app.Env, m dialogs.Mouse) app.Outcome {
	rows := v.rows()
	if m.Wheel != 0 {
		d := 1
		if m.Wheel < 0 {
			d = -1
		}
		v.step(rows, d)
		return app.Outcome{}
	}
	if !m.Release {
		return app.Outcome{}
	}
	if m.Y == v.tabY {
		for i, r := range v.tabX {
			if m.X >= r[0] && m.X < r[1] && i != v.tab {
				v.switchTab(i - v.tab)
			}
		}
		return app.Outcome{}
	}
	i := v.listTop + m.Y - v.listY
	if m.Y < v.listY || i >= len(rows) || rows[i].Head {
		return app.Outcome{}
	}
	if i == v.sel {
		return v.toggle()
	}
	v.sel = i
	return app.Outcome{}
}

func (v *Customize) switchTab(d int) {
	n := len(customizeTabs)
	v.tab = (v.tab + d + n) % n
	v.sel = 0
	v.setNote("", false)
}

// Action implements app.View.
func (v *Customize) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.step(v.rows(), d)
		return app.Outcome{}, true
	}
	switch a {
	case keys.ActAgentNext:
		v.switchTab(1)
		return app.Outcome{}, true
	case keys.ActAgentPrev:
		v.switchTab(-1)
		return app.Outcome{}, true
	case keys.ActSubmit:
		return v.toggle(), true
	}
	return app.Outcome{}, false
}

// activeKind is the kind the keys act on: the tab's, or the selected row's in
// the All tab.
func (v *Customize) activeKind() customizeKind {
	if k := customizeTabs[v.tab].kind; k != "" {
		return k
	}
	if r, ok := v.refAt(); ok {
		return r.kind
	}
	return ""
}

// Key implements app.View.
func (v *Customize) Key(env app.Env, k dialogs.Key) app.Outcome {
	if isEsc(k) {
		return app.Outcome{Msgs: []any{home()}}
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch strings.ToLower(t) {
	case " ":
		return v.toggle()
	case copyKey:
		if out, ok := copyDiagnostics(env, v.failedSecs()...); ok {
			return out
		}
	case "r":
		var effs []store.Effect
		for _, id := range sectionsOf(v.tab) {
			if v.secs[id].retry() {
				effs = append(effs, app.PageLoad(app.PageCustomize, id))
			}
		}
		return app.Outcome{Effects: effs}
	case "j":
		v.step(v.rows(), 1)
	case "k":
		v.step(v.rows(), -1)
	case "n":
		return v.create(env)
	case "e":
		return v.editSkill()
	case "w":
		return v.writeSkill()
	case "l":
		return v.signIn()
	case "i":
		if v.activeKind() == kindSkills {
			return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", "Install skill: index URL", "placeholder", "https://...",
				"page", app.PageCustomize, "section", app.SecSkills, "op", app.OpSkillInstall, "input", "url",
				"then_title", "Install skill: name in the index", "then_input", "name")}}
		}
	}
	return app.Outcome{}
}

func (v *Customize) create(env app.Env) app.Outcome {
	switch k := v.activeKind(); k {
	case kindSkills:
		return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", "Create skill: name", "placeholder", "letters, digits, dot, dash, underscore",
			"page", app.PageCustomize, "section", app.SecSkills, "op", app.OpSkillCreate, "input", "name", "a.scope", "user")}}
	case kindMCP:
		return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", "Add MCP server: name",
			"page", app.PageCustomize, "section", app.SecMCP, "op", app.OpMCPCreate, "input", "name",
			"then_title", "Add MCP server: URL or command", "then_input", "target", "then_placeholder", "https://... or npx -y server")}}
	case kindAgents, kindCommands:
		id := app.SecCommands
		if k == kindAgents {
			id = app.SecAgents
		}
		if env.Composer != nil {
			env.Composer.SetText(setupPrompts[id])
		}
		return app.Outcome{Msgs: []any{home()}}
	}
	v.setNote("Nothing to create here. Open the Skills, MCPs, Subagents or Commands tab.", false)
	return app.Outcome{}
}

// Message implements app.MessageView.
func (v *Customize) Message(env app.Env, msg any) app.Outcome {
	if out, ok := v.extMessage(env, msg); ok {
		return out
	}
	switch m := msg.(type) {
	case app.PageLoaded:
		if m.Page != app.PageCustomize {
			break
		}
		switch d := m.Data.(type) {
		case []api.SkillInfo:
			v.skills = d
		case []api.CommandInfo:
			v.commands = d
		case []wire.AgentEntry:
			v.agents = d
		case []api.MCPStatus:
			v.mcp = d
		default:
			return app.Outcome{}
		}
		if s, ok := v.secs[m.Section]; ok {
			s.done()
		}
		v.clampSel(len(v.rows()))
	case app.PageFailed:
		if s, ok := v.secs[m.Section]; ok && m.Page == app.PageCustomize {
			s.fail(m)
		}
	case app.PageActionResult:
		if m.Page != app.PageCustomize {
			break
		}
		if m.Err != "" {
			v.setNote(m.Err, true)
			return app.Outcome{Msgs: []any{toast(env, store.ToastError, m.Err)}}
		}
		v.setNote("Done.", false)
	case app.ConfigReloaded:
		// MCP servers come from the configuration.
		if s := v.secs[app.SecMCP]; s.loaded && s.retry() {
			return reload(app.PageCustomize, app.SecMCP)
		}
		if s := v.secs[app.SecRules]; s.loaded && s.retry() {
			return reload(app.PageCustomize, app.SecRules)
		}
	}
	return app.Outcome{}
}

// failedSecs returns the sections the open tab reads, in order.
func (v *Customize) failedSecs() []*section {
	var out []*section
	for _, id := range sectionsOf(v.tab) {
		out = append(out, v.secs[id])
	}
	return out
}
