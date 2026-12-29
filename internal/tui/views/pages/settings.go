package pages

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// SettingsPage is one page of the settings, as the Web_App lists it.
type SettingsPage struct{ ID, Label string }

// SettingsPages are the settings pages in the order and with the labels of
// the Web_App (internal/tui/fixtures/settings-pages.json). Requirement 11.1
// names the same pages as General, Appearance, Providers, Models, Approvals,
// MCP, Skills, Plugins, Projects, Knowledge Graph and Account; the Web_App has
// no Account page and calls three pages Models before Providers, Security
// knowledge graph and Saved approvals, so the Web_App's list is followed.
var SettingsPages = []SettingsPage{
	{"general", "General"},
	{"appearance", "Appearance"},
	{"models", "Models"},
	{"providers", "Providers"},
	{"knowledge-graph", "Security knowledge graph"},
	{"projects", "Projects"},
	{"mcp", "MCP"},
	{"plugins", "Plugins"},
	{"skills", "Skills"},
	{"approvals", "Saved approvals"},
}

type fieldKind int

const (
	fText fieldKind = iota
	fBool
	fEnum
)

// field is one setting written through the Core config endpoint.
type field struct {
	Path  []string
	Label string
	Kind  fieldKind
	Def   bool     // value of a bool that is unset
	Enum  []string // choices of an enum; the first is the default
}

func (f field) key() string { return strings.Join(f.Path, ".") }

var settingsFields = map[string][]field{
	"general": {
		{Path: []string{"model"}, Label: "Default model (provider/model)", Kind: fText},
		{Path: []string{"small_model"}, Label: "Title model (provider/model)", Kind: fText},
		{Path: []string{"default_agent"}, Label: "Default agent", Kind: fText},
		{Path: []string{"compaction", "auto"}, Label: "Automatic compaction", Kind: fBool, Def: true},
		{Path: []string{"compaction", "precompute"}, Label: "Background summaries", Kind: fBool},
		{Path: []string{"snapshot", "enabled"}, Label: "Change tracking", Kind: fBool, Def: true},
		{Path: []string{"codemode", "enabled"}, Label: "Codemode", Kind: fBool, Def: true},
		{Path: []string{"vuln", "online_lookups"}, Label: "Online vulnerability lookups", Kind: fBool, Def: true},
	},
	"appearance": {
		{Path: []string{"tui", "theme_mode"}, Label: "Theme mode", Kind: fEnum, Enum: []string{"system", "light", "dark"}},
		{Path: []string{"tui", "theme"}, Label: "Theme", Kind: fText},
	},
}

// lookup reads a dotted path of the configuration.
func lookup(cfg api.Config, path []string) (any, bool) {
	raw, ok := cfg[path[0]]
	if !ok {
		return nil, false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	for _, p := range path[1:] {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[p]; !ok {
			return nil, false
		}
	}
	return v, true
}

// show is the displayed value of a field: the Core's, or its default.
func (f field) show(cfg api.Config) string {
	v, set := lookup(cfg, f.Path)
	switch f.Kind {
	case fBool:
		b := f.Def
		if x, ok := v.(bool); ok && set {
			b = x
		}
		if b {
			return "on"
		}
		return "off"
	case fEnum:
		if s, ok := v.(string); ok && s != "" {
			return s
		}
		return f.Enum[0]
	}
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return "(unset)"
}

// Settings is the Settings page: the settings pages in Web_App order, config
// writes that show the value the Core returns, and validation errors next to
// the field (Requirements 11.1, 11.9 to 11.11).
type Settings struct {
	base
	page     int
	secs     map[string]*section
	cfg      api.Config
	data     map[string]any
	fieldErr map[string]string

	// Where the last wide render put the page list and the rows, for Mouse.
	navW, listY, listTop int
}

var (
	_ app.View        = (*Settings)(nil)
	_ app.MessageView = (*Settings)(nil)
)

func (v *Settings) init() {
	v.secs = map[string]*section{}
	v.data = map[string]any{}
	v.fieldErr = map[string]string{}
	for _, p := range SettingsPages {
		v.secs[p.ID] = &section{name: "Settings " + p.Label}
	}
}

func (v *Settings) id() string { return SettingsPages[v.page].ID }

// Page returns the id of the page that is showing.
func (v *Settings) Page() string { return v.id() }

// Config returns the configuration the page last received from the Core.
func (v *Settings) Config() api.Config { return v.cfg }

func onOff(on bool) string {
	if on {
		return "[x] "
	}
	return "[ ] "
}

func (v *Settings) rows() []line {
	id := v.id()
	var out []line
	if id == "general" {
		l, _ := v.generalLayout()
		return l
	}
	if fs, ok := settingsFields[id]; ok {
		for _, f := range fs {
			out = append(out, line{Text: f.Label + ": " + f.show(v.cfg)})
			if e := v.fieldErr[f.key()]; e != "" {
				// The Core's message sits right under the field (Requirement 11.11).
				out = append(out, line{Text: "    ^ " + e, Tok: tokError, Head: true})
			}
		}
		return out
	}
	switch d := v.data[id].(type) {
	case []wire.ProviderEntry:
		for _, p := range d {
			st := "not connected"
			if p.HasCredentials || p.Usable {
				st = "connected"
			}
			out = append(out, line{Text: p.Name + "  " + st})
		}
	case []wire.ModelEntry:
		for _, m := range d {
			out = append(out, line{Text: m.ProviderID + "/" + m.ModelID + "  " + m.Name})
		}
	case []api.PermissionRule:
		for _, r := range d {
			out = append(out, line{Text: r.Tool + "  " + r.Pattern})
		}
	case []api.MCPStatus:
		for _, m := range d {
			out = append(out, line{Text: onOff(m.Status != "disabled") + m.Name + "  " + m.Status + "  " + strconv.Itoa(m.Tools) + " tools"})
		}
	case []api.SkillInfo:
		for _, s := range d {
			out = append(out, line{Text: onOff(s.Enabled) + s.Name + "  " + s.Source})
		}
	case []api.PluginStatus:
		for _, p := range d {
			out = append(out, line{Text: onOff(p.Status != "disabled") + p.Name + "  " + p.Status})
		}
	case []api.Project:
		for _, p := range d {
			out = append(out, line{Text: p.Name + "  " + p.Root})
		}
	case map[string]json.RawMessage:
		keys := make([]string, 0, len(d))
		for k := range d {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, line{Text: k + ": " + string(d[k])})
		}
	}
	return out
}

func emptyText(id string) string {
	switch id {
	case "providers":
		return "No providers."
	case "models":
		return "No models."
	case "approvals":
		return "No saved approvals."
	case "mcp":
		return "No MCP servers."
	case "skills":
		return "No skills."
	case "plugins":
		return "No plugins."
	case "projects":
		return "No projects."
	}
	return "No entries."
}

func (v *Settings) hint() string {
	switch v.id() {
	case "general", "appearance":
		return "enter change  shift+tab page  r reload  esc back"
	case "mcp", "skills", "plugins":
		return "space enable/disable  shift+tab page  r reload  esc back"
	case "providers", "approvals", "projects":
		return "enter open  shift+tab page  r reload  esc back"
	}
	return "shift+tab page  r reload  esc back"
}

// Render implements app.View.
func (v *Settings) Render(env app.Env, w, h int) []string {
	id := v.id()
	sec := v.secs[id]
	rows := v.rows()
	st := sec.lines("r")
	if sec.loaded && len(st) == 0 && len(rows) == 0 {
		st = []string{emptyText(id)}
	}
	v.clampSel(len(rows))
	title := v.title
	v.title = "Settings: " + SettingsPages[v.page].Label
	defer func() { v.title = title }()
	if w < 60 {
		v.navW = 0
		pos := strconv.Itoa(v.page+1) + "/" + strconv.Itoa(len(SettingsPages))
		return v.frame(env, w, h, []string{"< " + SettingsPages[v.page].Label + " > " + pos}, rows, st, v.hint())
	}
	nc := v.opts.NoColor
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	lw := 30
	if w < 100 {
		lw = max(w/4, 22)
	}
	rw := w - lw - 1
	// The page list on the left, as in the Web_App: an icon and the label,
	// the open page marked with the primary bar.
	left := []string{" " + render.Bold + p("text-strong", "Settings") + render.Reset, ""}
	for i, sp := range SettingsPages {
		label := render.Truncate(settingsIcon(sp.ID)+"  "+sp.Label, lw-3)
		if i == v.page {
			left = append(left, p("primary", "▌")+" "+render.Bold+p("text-strong", label)+render.Reset)
			continue
		}
		left = append(left, "  "+p(tokWeak, label))
	}
	head := pageHeading(env, nc, SettingsPages[v.page].Label, settingsDesc[id], rw)
	foot := v.pageFoot(env, rw, st, v.hint())
	room := max(h-len(head)-len(foot), 1)
	_, field := settingsFields[id]
	field = field || id == "general" || id == "knowledge-graph"
	// Rows stay readable on a wide screen: the values sit at most 96 cells
	// from the bar.
	cw := min(rw, 96)
	list, top := styledList(env, nc, rows, v.sel, cw, room, field)
	v.navW, v.listY, v.listTop = lw, len(head), top
	right := append([]string(nil), head...)
	right = append(right, list...)
	for len(right) < h-len(foot) {
		right = append(right, "")
	}
	right = append(right, foot...)
	edge := p("border-weak-base", "│")
	out := make([]string, h)
	for i := range out {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		out[i] = l + strings.Repeat(" ", max(lw-render.Width(l), 0)) + edge + r
	}
	return out
}

// settingsNavY is the screen row of the first page in the page list.
const settingsNavY = 2

// Mouse implements app.MouseView: a click on a page in the list opens it, a
// click on a row selects it and a second click changes it; the wheel moves
// the selection.
func (v *Settings) Mouse(env app.Env, m dialogs.Mouse) app.Outcome {
	rows := v.rows()
	if m.Wheel != 0 {
		d := 1
		if m.Wheel < 0 {
			d = -1
		}
		v.step(rows, d)
		return app.Outcome{}
	}
	if !m.Release || v.navW == 0 {
		return app.Outcome{}
	}
	if m.X < v.navW {
		if i := m.Y - settingsNavY; i >= 0 && i < len(SettingsPages) && i != v.page {
			return v.switchPage(env, i-v.page)
		}
		return app.Outcome{}
	}
	i := v.listTop + m.Y - v.listY
	if m.Y < v.listY || i >= len(rows) || rows[i].Head {
		return app.Outcome{}
	}
	if i == v.sel {
		return v.activate(env, true)
	}
	v.sel = i
	return app.Outcome{}
}

// settingsIcon is the glyph of a settings page in the page list.
func settingsIcon(id string) string {
	switch id {
	case "general":
		return "≡"
	case "appearance":
		return "◐"
	case "models":
		return "◆"
	case "providers":
		return "⇄"
	case "knowledge-graph":
		return "◇"
	case "projects":
		return "▤"
	case "mcp":
		return "⊞"
	case "plugins":
		return "⊕"
	case "skills":
		return "✦"
	case "approvals":
		return "✓"
	}
	return "·"
}

// settingsDesc is the line under the title of each settings page.
var settingsDesc = map[string]string{
	"general":         "The defaults every new session starts with.",
	"appearance":      "Theme and colors of the terminal UI.",
	"models":          "Models of the connected providers.",
	"providers":       "Connect AI providers with an API key or by signing in.",
	"knowledge-graph": "The Bellu Intel security knowledge graph that ranks findings.",
	"projects":        "Folders Bellu Code works in.",
	"mcp":             "Model Context Protocol servers and their tools.",
	"plugins":         "Plugins the Core loads.",
	"skills":          "Skills the agent can use.",
	"approvals":       "Tool calls you chose to always allow.",
}

func (v *Settings) switchPage(env app.Env, d int) app.Outcome {
	n := len(SettingsPages)
	v.page = (v.page + d + n) % n
	v.sel = 0
	v.setNote("", false)
	return v.load(env)
}

func (v *Settings) load(env app.Env) app.Outcome {
	id := v.id()
	v.secs[id].retry()
	kv := []string{}
	if id == "approvals" && len(env.State.Projects) > 0 {
		kv = append(kv, "project_id", env.State.Projects[0].ID)
	}
	return reload(app.PageSettings, id, kv...)
}

// Action implements app.View.
func (v *Settings) Action(env app.Env, a keys.Action) (app.Outcome, bool) {
	if d, ok := moveAction(a); ok {
		v.step(v.rows(), d)
		return app.Outcome{}, true
	}
	switch a {
	case keys.ActAgentNext:
		return v.switchPage(env, 1), true
	case keys.ActAgentPrev:
		return v.switchPage(env, -1), true
	case keys.ActSubmit:
		return v.activate(env, true), true
	}
	return app.Outcome{}, false
}

// activate changes the selected field, or acts on the selected row. enter
// opens, edits and toggles; space only toggles.
func (v *Settings) activate(env app.Env, enter bool) app.Outcome {
	id := v.id()
	if id == "general" {
		return v.activateGeneral(env, enter)
	}
	if fs, ok := settingsFields[id]; ok {
		i := v.fieldAt(fs)
		if i < 0 {
			return app.Outcome{}
		}
		return v.edit(fs[i], enter)
	}
	switch d := v.data[id].(type) {
	case []api.MCPStatus:
		if v.sel < len(d) {
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageSettings, id, app.OpMCPToggle,
				"name", d[v.sel].Name, "enabled", strconv.FormatBool(d[v.sel].Status == "disabled"))}}
		}
	case []api.SkillInfo:
		if v.sel < len(d) {
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageSettings, id, app.OpSkillToggle,
				"name", d[v.sel].Name, "enabled", strconv.FormatBool(!d[v.sel].Enabled))}}
		}
	case []api.PluginStatus:
		if v.sel < len(d) {
			path, _ := json.Marshal([]string{"plugins", d[v.sel].Name, "enabled"})
			return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageSettings, id, app.OpConfigSet,
				"path", string(path), "kind", "bool", "value", strconv.FormatBool(d[v.sel].Status == "disabled"))}}
		}
	case []wire.ProviderEntry:
		if enter {
			return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: app.DialogProvider}}}}
		}
	case []api.PermissionRule:
		if enter {
			return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: app.DialogApprovals}}}}
		}
	case []api.Project:
		if enter {
			return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: app.PageProjects}}}}
		}
	}
	return app.Outcome{}
}

// fieldAt maps the selected row to its field: a field with an error takes two
// rows. It returns -1 when the selection is on no field.
func (v *Settings) fieldAt(fs []field) int {
	row := 0
	for i, f := range fs {
		if row == v.sel {
			return i
		}
		row++
		if v.fieldErr[f.key()] != "" {
			row++
		}
	}
	return -1
}

// edit starts the write of one field. Nothing changes on screen until the
// Core answers.
func (v *Settings) edit(f field, enter bool) app.Outcome {
	path, _ := json.Marshal(f.Path)
	set := func(kind, value string) app.Outcome {
		delete(v.fieldErr, f.key())
		return app.Outcome{Effects: []store.Effect{app.PageAction(app.PageSettings, v.id(), app.OpConfigSet,
			"path", string(path), "kind", kind, "value", value, "field", f.key())}}
	}
	switch f.Kind {
	case fBool:
		return set("bool", strconv.FormatBool(f.show(v.cfg) != "on"))
	case fEnum:
		cur := f.show(v.cfg)
		next := f.Enum[0]
		for i, e := range f.Enum {
			if e == cur {
				next = f.Enum[(i+1)%len(f.Enum)]
			}
		}
		return set("text", next)
	}
	if !enter {
		return app.Outcome{}
	}
	initial := f.show(v.cfg)
	if initial == "(unset)" {
		initial = ""
	}
	return app.Outcome{Msgs: []any{openDialog(DialogPrompt, "title", f.Label, "initial", initial, "required", "false",
		"page", app.PageSettings, "section", v.id(), "op", app.OpConfigSet,
		"a.path", string(path), "a.kind", "text", "a.field", f.key(), "input", "value")}}
}

// Key implements app.View.
func (v *Settings) Key(env app.Env, k dialogs.Key) app.Outcome {
	if isEsc(k) {
		v.page, v.sel = 0, 0
		return app.Outcome{Msgs: []any{home()}}
	}
	t, ok := printable(k)
	if !ok {
		return app.Outcome{}
	}
	switch strings.ToLower(t) {
	case " ":
		return v.activate(env, false)
	case copyKey:
		if out, ok := copyDiagnostics(env, v.secs[v.id()]); ok {
			return out
		}
	case "r":
		return v.load(env)
	case "j":
		v.step(v.rows(), 1)
	case "k":
		v.step(v.rows(), -1)
	}
	return app.Outcome{}
}

// Message implements app.MessageView.
func (v *Settings) Message(env app.Env, msg any) app.Outcome {
	switch m := msg.(type) {
	case app.OpenSettingsPage:
		for i, p := range SettingsPages {
			if p.ID == m.ID {
				v.page, v.sel = i, 0
				v.setNote("", false)
				out := v.load(env)
				out.Msgs = append(out.Msgs, store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: app.PageSettings}})
				return out
			}
		}
	case app.PageLoaded:
		if m.Page != app.PageSettings {
			break
		}
		if cfg, ok := m.Data.(api.Config); ok && (m.Section == "general" || m.Section == "appearance") {
			v.cfg = cfg
			for _, p := range []string{"general", "appearance"} {
				v.secs[p].done()
			}
		} else if s, ok := v.secs[m.Section]; ok {
			v.data[m.Section] = m.Data
			s.done()
		}
		v.clampSel(len(v.rows()))
	case app.PageFailed:
		if s, ok := v.secs[m.Section]; ok && m.Page == app.PageSettings {
			s.fail(m)
		}
	case app.PageActionResult:
		if m.Page != app.PageSettings {
			break
		}
		if m.Err != "" {
			// Validation failed: the message stays next to the field and the
			// field keeps its previous value (Requirement 11.11).
			if m.Field != "" {
				v.fieldErr[m.Field] = m.Err
			}
			note := m.Err
			if m.Request != "" {
				note += " (" + m.Request + ")" // the failed request, as in the Diagnostics_Screen
			}
			v.setNote(note, true)
			if m.Field == fieldWebSearch || m.Field == fieldFormatters {
				return app.Outcome{Msgs: []any{toast(env, store.ToastError, note)}} // Requirement 21.146
			}
			return app.Outcome{}
		}
		if cfg, ok := m.Data.(api.Config); ok && m.Field != "" {
			v.cfg = cfg // the Core's value (Requirement 11.9)
			delete(v.fieldErr, m.Field)
		}
		v.setNote("Saved.", false)
	case chosen:
		if m.Page == app.PageSettings {
			return v.generalChosen(m)
		}
	case input:
		if m.Page == app.PageSettings {
			return v.generalInput(m)
		}
	case app.ConfigReloaded:
		if m.Invalid {
			v.setNote("The Core could not read the changed configuration.", true)
			return app.Outcome{}
		}
		// Apply the reload to the page that is showing (Requirement 11.10).
		return v.load(env)
	}
	return app.Outcome{}
}
