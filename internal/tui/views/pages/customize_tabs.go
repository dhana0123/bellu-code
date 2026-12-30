package pages

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// customizeKind is one kind of item of the Customize page.
type customizeKind string

const (
	kindPlugins  customizeKind = "plugins"
	kindMCP      customizeKind = "mcp"
	kindSkills   customizeKind = "skills"
	kindAgents   customizeKind = "subagents"
	kindRules    customizeKind = "rules"
	kindCommands customizeKind = "commands"
	kindHooks    customizeKind = "hooks"
)

// customizeTabs are the tabs of the Customize page in the Web_App order
// (web/packages/app/src/customize/model.ts, Requirement 21.138).
var customizeTabs = []struct {
	id    string
	label string
	kind  customizeKind // "" for All
}{
	{"all", "All", ""},
	{"plugins", "Plugins", kindPlugins},
	{"mcp", "MCPs", kindMCP},
	{"skills", "Skills", kindSkills},
	{"subagents", "Subagents", kindAgents},
	{"rules", "Rules", kindRules},
	{"commands", "Commands", kindCommands},
	{"hooks", "Hooks", kindHooks},
}

// allKinds are the kinds the All tab lists, in tab order.
var allKinds = []customizeKind{kindPlugins, kindMCP, kindSkills, kindAgents, kindRules, kindCommands, kindHooks}

// Texts of the Rules and Hooks tabs (Requirement 21.140).
const (
	AgentsMDLine = "AGENTS.md in the project is always read"
	NoHooksText  = "No hooks. Hooks come from plugins or are compiled into Bellu Code."
)

// kindSections are the load sections each kind reads.
var kindSections = map[customizeKind][]string{
	kindPlugins:  {app.SecPlugins},
	kindMCP:      {app.SecMCP},
	kindSkills:   {app.SecSkills},
	kindAgents:   {app.SecAgents},
	kindRules:    {app.SecRules},
	kindCommands: {app.SecCommands},
	kindHooks:    {app.SecPlugins},
}

// customizeSections are all sections, in load order.
var customizeSections = []string{app.SecSkills, app.SecCommands, app.SecAgents, app.SecMCP, app.SecPlugins, app.SecRules}

// sectionsOf returns the sections the tab needs.
func sectionsOf(tab int) []string {
	k := customizeTabs[tab].kind
	if k == "" {
		return customizeSections
	}
	return kindSections[k]
}

// custRef says what a list row stands for.
type custRef struct {
	kind customizeKind
	i    int // index in the kind's data
	head bool
}

var skillScopes = map[string]string{"builtin": "Built-in", "cache": "Installed", "global": "User", "project": "Project", "config": "Config folders"}

// SkillScope is the scope label of a skill (the Web_App's skillScope).
func SkillScope(s api.SkillInfo) string {
	if s.Source == "plugin" {
		if s.Plugin != "" {
			return "Plugin · " + s.Plugin
		}
		return "Plugin"
	}
	if l, ok := skillScopes[s.Source]; ok {
		return l
	}
	return s.Source
}

var commandScopes = map[string]string{"builtin": "Built-in", "file": "Command files", "config": "Config"}

func commandScope(src string) string {
	if l, ok := commandScopes[src]; ok {
		return l
	}
	return src
}

// subagents returns the agents the Subagents tab lists: the visible ones that
// run as subagents, like the Web_App.
func (v *Customize) subagents() []int {
	var out []int
	for i, a := range v.agents {
		if !a.Hidden && (a.Mode == "subagent" || a.Mode == "all") {
			out = append(out, i)
		}
	}
	return out
}

// RulePaths returns the paths in `instructions` of the Core configuration.
func RulePaths(cfg api.Config) []string {
	raw, ok := cfg["instructions"]
	if !ok {
		return nil
	}
	var out []string
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

type hookRef struct{ plugin, hook string }

// Hooks returns the hooks of each plugin, in plugin order (Requirement 21.140).
func Hooks(plugins []api.PluginStatus) []hookRef {
	var out []hookRef
	for _, p := range plugins {
		for _, h := range p.Hooks {
			out = append(out, hookRef{p.Name, h})
		}
	}
	return out
}

func scoped(scope, text string, all bool) string {
	if all {
		return text + "  [" + scope + "]"
	}
	return text
}

// kindRows returns the rows of one kind. In the All tab every row names its
// scope.
func (v *Customize) kindRows(k customizeKind, all bool) ([]line, []custRef) {
	var out []line
	var refs []custRef
	add := func(l line, i int) { out, refs = append(out, l), append(refs, custRef{kind: k, i: i, head: l.Head}) }
	switch k {
	case kindSkills:
		for i, s := range v.skills {
			txt := check(s.Enabled) + s.Name + "  " + s.Source + "  " + s.Description
			if all {
				txt = check(s.Enabled) + s.Name + "  [" + SkillScope(s) + "]  " + s.Description
			}
			add(line{Text: txt}, i)
		}
	case kindCommands:
		for i, c := range v.commands {
			txt := "/" + c.Name + "  " + c.Source + "  " + c.Description
			if all {
				txt = "/" + c.Name + "  [" + commandScope(c.Source) + "]  " + c.Description
			}
			add(line{Text: txt}, i)
		}
	case kindAgents:
		for _, i := range v.subagents() {
			a := v.agents[i]
			kind := "custom"
			if a.Builtin {
				kind = "built-in"
			}
			txt := a.Name + "  " + a.Mode + "  " + kind + "  " + a.Description
			if all {
				txt = a.Name + "  [" + map[bool]string{true: "Built-in", false: "User"}[a.Builtin] + "]  " + a.Description
			}
			add(line{Text: txt}, i)
		}
	case kindMCP:
		for i, m := range v.mcp {
			txt := check(m.Status != "disabled") + m.Name + "  " + m.Status + "  " + strconv.Itoa(m.Tools) + " tools"
			if m.Auth == "required" {
				txt += "  sign-in needed"
			}
			if m.Error != "" {
				txt += "  " + m.Error
			}
			l := line{Text: scoped("Servers", txt, all)}
			if m.Status == "failed" {
				l.Tok = tokError
			}
			add(l, i)
		}
	case kindPlugins:
		for i, p := range v.plugins {
			txt := check(p.Status != "disabled") + p.Name + "  " + p.Status
			if n := len(p.Tools); n > 0 {
				txt += "  " + strconv.Itoa(n) + " tools"
			}
			if n := len(p.Hooks); n > 0 {
				txt += "  " + strconv.Itoa(n) + " hooks"
			}
			if p.Error != "" {
				txt += "  " + p.Error
			}
			l := line{Text: scoped("Configured", txt, all)}
			if p.Status == "failed" {
				l.Tok = tokError
			}
			add(l, i)
		}
	case kindRules:
		for i, p := range RulePaths(v.cfg) {
			add(line{Text: scoped("Config", p, all)}, i)
		}
		add(line{Text: AgentsMDLine, Tok: tokWeak, Head: true}, -1)
	case kindHooks:
		for i, h := range Hooks(v.plugins) {
			add(line{Text: scoped("Plugin · "+h.plugin, h.hook+"  From plugin "+h.plugin, all)}, i)
		}
	}
	return out, refs
}

var kindLabels = map[customizeKind]string{
	kindPlugins: "Plugins", kindMCP: "MCP servers", kindSkills: "Skills", kindAgents: "Subagents",
	kindRules: "Rules", kindCommands: "Commands", kindHooks: "Hooks",
}

// layout builds the rows of the active tab. The All tab lists every kind under
// its heading with the scope of each item (Requirement 21.138).
func (v *Customize) layout() ([]line, []custRef) {
	t := customizeTabs[v.tab]
	if t.kind != "" {
		return v.kindRows(t.kind, false)
	}
	var out []line
	var refs []custRef
	for _, k := range allKinds {
		rows, rr := v.kindRows(k, true)
		if len(rows) == 0 {
			continue
		}
		out = append(out, line{Text: kindLabels[k] + " (" + strconv.Itoa(countSelectable(rows)) + ")", Head: true})
		refs = append(refs, custRef{head: true})
		out, refs = append(out, rows...), append(refs, rr...)
	}
	return out, refs
}

func countSelectable(rows []line) int {
	n := 0
	for _, r := range rows {
		if !r.Head {
			n++
		}
	}
	return n
}

func (v *Customize) rows() []line { l, r := v.layout(); v.refs = r; return l }

// refAt is what the selected row stands for.
func (v *Customize) refAt() (custRef, bool) {
	v.rows()
	if v.sel < 0 || v.sel >= len(v.refs) || v.refs[v.sel].head {
		return custRef{}, false
	}
	return v.refs[v.sel], true
}

// sectionErrors returns the load state lines of the sections the tab reads.
func (v *Customize) statusLines() []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range sectionsOf(v.tab) {
		if seen[id] {
			continue
		}
		seen[id] = true
		if l := v.secs[id].lines("r"); len(l) > 0 && !(customizeTabs[v.tab].kind == "" && v.secs[id].loaded) {
			out = append(out, l...)
		}
	}
	return out
}

func (v *Customize) allLoaded() bool {
	for _, id := range sectionsOf(v.tab) {
		if !v.secs[id].loaded {
			return false
		}
	}
	return true
}

// emptyText is the text of an empty tab.
func (v *Customize) emptyText() string {
	switch customizeTabs[v.tab].kind {
	case kindHooks:
		return NoHooksText
	case "":
		return "Nothing to customize yet."
	}
	return "No " + strings.ToLower(customizeTabs[v.tab].label) + "."
}

func (v *Customize) hint() string {
	base := "tab section  r reload  esc back"
	r, _ := v.refAt()
	kind := customizeTabs[v.tab].kind
	if kind == "" {
		kind = r.kind
	}
	switch kind {
	case kindSkills:
		return "space enable/disable  e edit file  n create  i install  " + base
	case kindMCP:
		return "space enable/disable  l sign in  n add  " + base
	case kindPlugins:
		return "space enable/disable  " + base
	case kindAgents, kindCommands:
		return "n create with Bellu Code  " + base
	}
	return base
}

// ---- toggles and actions ----

// toggle enables or disables the selected item. The item keeps its state until
// the Core confirms (Requirements 10.10 and 21.139).
func (v *Customize) toggle() app.Outcome {
	r, ok := v.refAt()
	if !ok {
		return app.Outcome{}
	}
	switch r.kind {
	case kindSkills:
		if r.i < len(v.skills) {
			s := v.skills[r.i]
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecSkills, app.OpSkillToggle,
				"name", s.Name, "enabled", strconv.FormatBool(!s.Enabled))}}
		}
	case kindMCP:
		if r.i < len(v.mcp) {
			m := v.mcp[r.i]
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecMCP, app.OpMCPToggle,
				"name", m.Name, "enabled", strconv.FormatBool(m.Status == "disabled"))}}
		}
	case kindPlugins:
		if r.i < len(v.plugins) {
			p := v.plugins[r.i]
			path := jsonOf([]string{"plugins", p.Name, "enabled"})
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecPlugins, app.OpConfigSet,
				"path", path, "kind", "bool", "value", strconv.FormatBool(p.Status == "disabled"))}}
		}
	}
	return app.Outcome{}
}

// signIn starts the sign-in of the selected MCP server (Requirement 21.141).
func (v *Customize) signIn() app.Outcome {
	r, ok := v.refAt()
	if !ok || r.kind != kindMCP || r.i >= len(v.mcp) {
		v.setNote("Select an MCP server to sign in.", false)
		return app.Outcome{}
	}
	m := v.mcp[r.i]
	if m.Auth != "required" {
		v.setNote(m.Name+" does not need a sign-in.", false)
		return app.Outcome{}
	}
	v.setNote("", false)
	v.authName, v.authRounds = m.Name, 0
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecMCP, app.OpMCPAuth, "name", m.Name)}}
}

// skillEdit is the skill file the page is editing. text is what the editor
// saved; it stays after a failed write so the user does not lose it.
type skillEdit struct {
	name, orig, text string
	failed           bool
}

const editTagSkill = "customize.skill:"

// editSkill reads the skill file; the editor opens when it arrives
// (Requirement 21.142). After a failed write it opens on the kept text.
func (v *Customize) editSkill() app.Outcome {
	r, ok := v.refAt()
	if !ok || r.kind != kindSkills || r.i >= len(v.skills) {
		v.setNote("Select a skill to edit.", false)
		return app.Outcome{}
	}
	name := v.skills[r.i].Name
	if v.edit != nil && v.edit.failed && v.edit.name == name {
		return app.Outcome{Msgs: []any{app.EditRequest{Tag: editTagSkill + name, Text: v.edit.text}}}
	}
	v.edit = &skillEdit{name: name}
	v.setNote("", false)
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecSkills, app.OpSkillFileRead, "name", name)}}
}

// writeSkill writes the edited file again after a failed write.
func (v *Customize) writeSkill() app.Outcome {
	if v.edit == nil || !v.edit.failed {
		v.setNote("There is no edited skill file to write.", false)
		return app.Outcome{}
	}
	v.edit.failed = false
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecSkills, app.OpSkillFileWrite,
		"name", v.edit.name, "text", v.edit.text)}}
}

// extMessage handles the messages of the Customize extension. It reports
// whether msg was one of them.
func (v *Customize) extMessage(env app.Env, msg any) (app.Outcome, bool) {
	switch m := msg.(type) {
	case app.PageLoaded:
		if m.Page != app.PageCustomize {
			return app.Outcome{}, false
		}
		switch d := m.Data.(type) {
		case []api.PluginStatus:
			v.plugins = d
		case api.Config:
			v.cfg = d
		default:
			return app.Outcome{}, false
		}
		if s, ok := v.secs[m.Section]; ok {
			s.done()
		}
		v.clampSel(len(v.rows()))
		return app.Outcome{}, true
	case app.PageActionResult:
		if m.Page != app.PageCustomize {
			return app.Outcome{}, false
		}
		switch m.Op {
		case app.OpMCPAuth:
			return v.authStarted(env, m), true
		case app.OpSkillFileRead:
			return v.fileRead(env, m), true
		case app.OpSkillFileWrite:
			return v.fileWritten(env, m), true
		}
		if m.Err != "" && m.Request != "" {
			// Name the failed request in the toast as well as the note.
			text := m.Err + " (" + m.Request + ")"
			v.setNote(text, true)
			return app.Outcome{Msgs: []any{toast(env, store.ToastError, text)}}, true
		}
		return app.Outcome{}, false
	case app.EditResult:
		if strings.HasPrefix(m.Tag, editTagSkill) {
			return v.edited(m), true
		}
	case app.MCPAuthPolled:
		return v.authPolled(m), true
	}
	return app.Outcome{}, false
}

func (v *Customize) failure(env app.Env, m app.PageActionResult) app.Outcome {
	text := m.Err
	if m.Request != "" {
		text += " (" + m.Request + ")"
	}
	v.setNote(text, true)
	return app.Outcome{Msgs: []any{toast(env, store.ToastError, text)}}
}

// authStarted shows the URL and the code the Core returned and starts reading
// the server status until the sign-in is done.
func (v *Customize) authStarted(env app.Env, m app.PageActionResult) app.Outcome {
	if m.Err != "" {
		return v.failure(env, m)
	}
	a, _ := m.Data.(api.MCPAuthStart)
	name := v.authName
	text := "Open this address in a browser to sign in to " + name + ":\n" + a.URL
	if a.Code != "" {
		text += "\nCode: " + a.Code
	}
	text += "\nThe page updates when the sign-in is done."
	v.setNote("Waiting for the sign-in of "+name+"...", false)
	return app.Outcome{
		Msgs:    []any{openInfo("Sign in to "+name, text)},
		Effects: []store.Effect{store.NewEffect(app.EffMCPAuthWait, "name", name)},
	}
}

// maxAuthRounds bounds the waiting: 20 reads of 6 seconds is 2 minutes.
const maxAuthRounds = 20

func (v *Customize) authPolled(m app.MCPAuthPolled) app.Outcome {
	if m.Name != v.authName || v.authName == "" {
		return app.Outcome{}
	}
	switch {
	case m.Err != "":
		v.setNote("Could not read the status of "+m.Name+": "+m.Err, true)
		v.authName = ""
	case m.Auth != "required":
		v.setNote("Signed in to "+m.Name+".", false)
		v.authName = ""
	default:
		v.authRounds++
		if v.authRounds >= maxAuthRounds {
			v.setNote("Sign-in of "+m.Name+" is not done yet. Press r to read the status again.", false)
			v.authName = ""
			return app.Outcome{}
		}
		return app.Outcome{Effects: []store.Effect{store.NewEffect(app.EffMCPAuthWait, "name", m.Name)}}
	}
	return app.Outcome{}
}

// fileRead opens the editor on the skill file.
func (v *Customize) fileRead(env app.Env, m app.PageActionResult) app.Outcome {
	if m.Err != "" {
		return v.failure(env, m)
	}
	f, _ := m.Data.(api.SkillFile)
	if v.edit == nil || v.edit.name == "" {
		return app.Outcome{}
	}
	name := v.edit.name
	if !f.Editable {
		v.setNote(name+" cannot be edited here: it is an installed or plugin skill.", false)
		v.edit = nil
		return app.Outcome{}
	}
	v.edit = &skillEdit{name: name, orig: f.Text, text: f.Text}
	return app.Outcome{Msgs: []any{app.EditRequest{Tag: editTagSkill + name, Text: f.Text}}}
}

// edited writes the file when the editor saved changes.
func (v *Customize) edited(m app.EditResult) app.Outcome {
	name := strings.TrimPrefix(m.Tag, editTagSkill)
	if v.edit == nil || v.edit.name != name {
		return app.Outcome{}
	}
	if m.Err != nil {
		v.setNote("The editor failed: "+m.Err.Error(), true)
		return app.Outcome{}
	}
	if m.Text == v.edit.orig && !v.edit.failed {
		v.setNote("No changes to "+name+".", false)
		v.edit = nil
		return app.Outcome{}
	}
	v.edit.text, v.edit.failed = m.Text, false
	return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageCustomize, app.SecSkills, app.OpSkillFileWrite, "name", name, "text", m.Text)}}
}

// fileWritten reports the write. A rejected write keeps the edited text, so
// `e` opens the editor on it again and `w` writes it again.
func (v *Customize) fileWritten(env app.Env, m app.PageActionResult) app.Outcome {
	if m.Err != "" {
		if v.edit != nil {
			v.edit.failed = true
		}
		out := v.failure(env, m)
		v.setNote(m.Err+" The edited file is kept: press e to edit it again or w to write it again.", true)
		return out
	}
	v.setNote("Saved the skill file.", false)
	v.edit = nil
	return app.Outcome{}
}
