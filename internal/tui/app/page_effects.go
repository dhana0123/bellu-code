package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Page route names (store.Route.Page) of the destinations other than Home and
// Session. They are the IDs of Destinations.
const (
	PageProjects  = "projects"
	PageCustomize = "customize"
	PageSettings  = "settings"
	PageFindings  = "security-findings"
	PageBOM       = "security-bom"
	PageScanners  = "security-scanners"
)

// Sections of the Customize page.
const (
	SecSkills   = "skills"
	SecCommands = "commands"
	SecAgents   = "agents"
	SecMCP      = "mcp"
)

// Effect kinds of the pages, run through Runner.Custom.
const (
	// EffPageLoad loads the data of one page section (args: page, section,
	// project_id for the settings approvals page).
	EffPageLoad store.EffectKind = "page_load"
	// EffPageAction runs one write of a page (args: page, section, op and the
	// arguments of the op).
	EffPageAction store.EffectKind = "page_action"
)

// Ops of EffPageAction.
const (
	OpProjectAdd   = "project_add"   // path
	OpProjectDel   = "project_del"   // id
	OpSkillToggle  = "skill_toggle"  // name, enabled
	OpSkillCreate  = "skill_create"  // name, description, scope
	OpSkillInstall = "skill_install" // url, name
	OpMCPToggle    = "mcp_toggle"    // name, enabled
	OpMCPCreate    = "mcp_create"    // name, target (a URL, or a command line)
	OpConfigSet    = "config_set"    // path (JSON array of keys), kind (text|bool|json), value, field
)

// PageLoaded carries the data of one section. Data is []api.Project for
// projects, []api.SkillInfo, []api.CommandInfo, []wire.AgentEntry or
// []api.MCPStatus for the Customize sections, api.Config for the settings
// general and appearance sections, and so on (see PageEffects.load).
type PageLoaded struct {
	Page, Section string
	Data          any
}

// PageFailed reports a section that could not be loaded. Unavailable is set
// when this Core does not serve the endpoint (HTTP 404).
type PageFailed struct {
	Page, Section string
	Err           string
	Unavailable   bool
	// Request names the failed request as `METHOD path status`, empty when the
	// error carries none (Requirement 21.137).
	Request string
}

// PageActionResult is the answer to an EffPageAction. On success Data holds
// the value the Core returned (api.Config for a config patch). On failure Err
// holds the Core error message; Field names the settings field of a rejected
// config write.
type PageActionResult struct {
	Page, Section, Op, Field string
	Data                     any
	Err                      string
	// Request names the failed request, like PageFailed.Request.
	Request string
}

// ConfigReloaded reports that the Core reloaded its configuration
// (config.updated) or rejected a changed file (config.invalid).
type ConfigReloaded struct{ Invalid bool }

// PageAPI is the part of *api.Client the pages use. *api.Client satisfies it;
// tests pass a fake.
type PageAPI interface {
	Projects(ctx context.Context) ([]api.Project, error)
	AddProject(ctx context.Context, in api.AddProject) (api.Project, error)
	RemoveProject(ctx context.Context, id string) error
	Skills(ctx context.Context) ([]api.SkillInfo, error)
	Commands(ctx context.Context, sessionID string) ([]api.CommandInfo, error)
	Agents(ctx context.Context) ([]wire.AgentEntry, error)
	MCP(ctx context.Context) ([]api.MCPStatus, error)
	Plugins(ctx context.Context) ([]api.PluginStatus, error)
	UpdateSkill(ctx context.Context, name string, enabled bool) (api.SkillInfo, error)
	CreateSkill(ctx context.Context, in api.CreateSkill) (api.SkillInfo, error)
	InstallSkill(ctx context.Context, in api.InstallSkill) (api.SkillInfo, error)
	CreateMCP(ctx context.Context, in api.CreateMCP) error
	Config(ctx context.Context) (api.Config, error)
	PatchConfig(ctx context.Context, patch map[string]any) (api.Config, error)
	Providers(ctx context.Context) ([]wire.ProviderEntry, error)
	Models(ctx context.Context, providerID string) ([]wire.ModelEntry, error)
	PermissionRules(ctx context.Context, projectID string) ([]api.PermissionRule, error)
	GraphStatus(ctx context.Context) (map[string]json.RawMessage, error)
	Findings(ctx context.Context, q api.FindingsQuery) (api.FindingsPage, error)
	SBOMAssets(ctx context.Context) ([]api.SBOMAsset, error)
	SBOMPackages(ctx context.Context, assetID string, limit int) ([]api.SBOMPackage, error)
	Scanners(ctx context.Context) (api.ScannerPage, error)
	ScanRoots(ctx context.Context) (api.ScanRootPage, error)
}

var _ PageAPI = (*api.Client)(nil)

// Limits of the page requests.
const (
	// PageTimeout bounds one page request.
	PageTimeout = 10 * time.Second
	// FindingsLimit is the number of findings one load asks for.
	FindingsLimit = 200
	// SBOMLimit is the number of packages read per asset.
	SBOMLimit = 500
)

// BOMAsset is the SBOM of one asset.
type BOMAsset struct {
	Asset    api.SBOMAsset
	Packages []api.SBOMPackage
}

// ScannersData is the data of the Security Scanners page.
type ScannersData struct {
	Scanners api.ScannerPage
	Roots    api.ScanRootPage
}

// PageEffects runs the loads and writes of the pages.
type PageEffects struct {
	API PageAPI
}

// RegisterPageEffects registers the page effects in r. The pages themselves
// register with reg.Page (see views/pages.Register).
func RegisterPageEffects(r *Runner, a PageAPI) *PageEffects {
	e := &PageEffects{API: a}
	if r != nil {
		if r.Custom == nil {
			r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
		}
		r.Custom[EffPageLoad] = e.run
		r.Custom[EffPageAction] = e.act
		registerPageExt(r, e)
	}
	return e
}

// PageLoad returns the effect that loads a section.
func PageLoad(page, section string, kv ...string) store.Effect {
	return store.NewEffect(EffPageLoad, append([]string{"page", page, "section", section}, kv...)...)
}

// PageAction returns the effect that runs an op of a page.
func PageAction(page, section, op string, kv ...string) store.Effect {
	return store.NewEffect(EffPageAction, append([]string{"page", page, "section", section, "op", op}, kv...)...)
}

// pageEnterEffects returns the loads that open a page route.
func pageEnterEffects(r store.Route) []store.Effect {
	if r.Kind != store.RoutePage {
		return nil
	}
	switch r.Page {
	case PageCustomize:
		return []store.Effect{PageLoad(PageCustomize, SecSkills), PageLoad(PageCustomize, SecCommands),
			PageLoad(PageCustomize, SecAgents), PageLoad(PageCustomize, SecMCP),
			PageLoad(PageCustomize, SecPlugins), PageLoad(PageCustomize, SecRules)}
	case PageSettings:
		return []store.Effect{PageLoad(PageSettings, "general")}
	case PageProjects, PageFindings, PageBOM, PageScanners:
		return []store.Effect{PageLoad(r.Page, "")}
	}
	return nil
}

// navRoutes maps the navigation actions to their routes.
var navRoutes = map[keys.Action]store.Route{
	keys.ActGoProjects:  {Kind: store.RoutePage, Page: PageProjects},
	keys.ActGoCustomize: {Kind: store.RoutePage, Page: PageCustomize},
	keys.ActGoSettings:  {Kind: store.RoutePage, Page: PageSettings},
	keys.ActGoFindings:  {Kind: store.RoutePage, Page: PageFindings},
	keys.ActGoBOM:       {Kind: store.RoutePage, Page: PageBOM},
	keys.ActGoScanners:  {Kind: store.RoutePage, Page: PageScanners},
}

// pageMessage is the root's hook for page messages. It turns the Core's
// config events into ConfigReloaded, which the pages receive like any app
// message, and applies loaded configuration to the state. It reports whether
// msg is consumed.
func (m *Model) pageMessage(q *queue, msg any) bool {
	switch v := msg.(type) {
	case api.EventMsg:
		switch v.Type {
		case event.TypeConfigUpdated:
			q.msgs = append(q.msgs, ConfigReloaded{})
			return true
		case event.TypeConfigInvalid:
			q.msgs = append(q.msgs, ConfigReloaded{Invalid: true})
			return true
		}
	case PageLoaded:
		switch d := v.Data.(type) {
		case []api.Project:
			m.st.Projects = projectList(m.st.Projects, d)
		case api.Config:
			m.applyConfig(d)
		}
	case SwitchProject:
		m.switchProject(v.ID)
	case PageActionResult:
		if cfg, ok := v.Data.(api.Config); ok && v.Err == "" {
			m.applyConfig(cfg)
		}
	}
	return false
}

// projectList converts the Core projects to the store list. The project that
// is first in prev stays first when the Core still lists it, so a switch made
// in the terminal survives a reload; otherwise the Core's current project is
// first (the Home_View scopes its sessions to the first entry).
func projectList(prev []store.Project, in []api.Project) []store.Project {
	first := ""
	if len(prev) > 0 {
		first = prev[0].ID
	}
	has := false
	for _, p := range in {
		has = has || p.ID == first
	}
	rank := func(p api.Project) int {
		if (has && p.ID == first) || (!has && p.Current) {
			return 0
		}
		return 1
	}
	var out []store.Project
	for r := 0; r < 2; r++ {
		for _, p := range in {
			if rank(p) == r {
				out = append(out, store.Project{ID: p.ID, Name: p.Name, Path: p.Root})
			}
		}
	}
	return out
}

// applyConfig applies the tui theme mode of a configuration to the state, so
// that a settings write or a reload shows in every view (Requirement 11.10).
func (m *Model) applyConfig(cfg api.Config) {
	raw, ok := cfg["tui"]
	if !ok {
		return
	}
	var sec struct {
		ThemeMode string `json:"theme_mode"`
	}
	if json.Unmarshal(raw, &sec) != nil || sec.ThemeMode == "" || sec.ThemeMode == m.st.Prefs.ThemeMode {
		return
	}
	switch sec.ThemeMode {
	case "light", "dark", "system":
		m.st.Prefs.ThemeMode = sec.ThemeMode
		m.st.Theme.Mode = dialogs.ResolveMode(sec.ThemeMode, m.st.Theme.Background)
	}
}

// SwitchProject makes the project the current one: the Home_View and the
// Session_View scope to the first project of the state.
type SwitchProject struct{ ID string }

func (m *Model) switchProject(id string) bool {
	for i, p := range m.st.Projects {
		if p.ID == id {
			list := append([]store.Project{p}, m.st.Projects[:i]...)
			m.st.Projects = append(list, m.st.Projects[i+1:]...)
			return true
		}
	}
	return false
}

// ---- effects ----

func pageCtx(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, PageTimeout)
}

func failed(page, section string, err error) PageFailed {
	f := PageFailed{Page: page, Section: section, Err: dialogs.Redact(err.Error()), Request: api.RequestLine(err)}
	var ae *api.APIError
	if errors.As(err, &ae) {
		f.Unavailable = ae.Status == 404
		f.Err = dialogs.Redact(ae.Message)
		return f
	}
	f.Err = dialogs.Redact(coreErr(err).Error())
	return f
}

func (e *PageEffects) run(ctx context.Context, eff store.Effect) []any {
	page, section := eff.Args["page"], eff.Args["section"]
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	data, err := e.load(ctx, page, section, eff.Args["project_id"])
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{failed(page, section, err)}
	}
	return []any{PageLoaded{Page: page, Section: section, Data: data}}
}

func (e *PageEffects) load(ctx context.Context, page, section, projectID string) (any, error) {
	a := e.API
	switch page {
	case PageProjects:
		return a.Projects(ctx)
	case PageCustomize:
		switch section {
		case SecSkills:
			return a.Skills(ctx)
		case SecCommands:
			return a.Commands(ctx, "")
		case SecAgents:
			return a.Agents(ctx)
		case SecMCP:
			return a.MCP(ctx)
		}
	case PageSettings:
		switch section {
		case "general", "appearance":
			return a.Config(ctx)
		case "providers":
			return a.Providers(ctx)
		case "models":
			return a.Models(ctx, "")
		case "approvals":
			return a.PermissionRules(ctx, projectID)
		case "mcp":
			return a.MCP(ctx)
		case "skills":
			return a.Skills(ctx)
		case "plugins":
			return a.Plugins(ctx)
		case "projects":
			return a.Projects(ctx)
		case "knowledge-graph":
			return a.GraphStatus(ctx)
		}
	case PageFindings:
		return a.Findings(ctx, api.FindingsQuery{Limit: FindingsLimit})
	case PageBOM:
		assets, err := a.SBOMAssets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]BOMAsset, 0, len(assets))
		for _, as := range assets {
			pk, err := a.SBOMPackages(ctx, as.AssetID, SBOMLimit)
			if err != nil {
				return nil, err
			}
			out = append(out, BOMAsset{Asset: as, Packages: pk})
		}
		return out, nil
	case PageScanners:
		sc, err := a.Scanners(ctx)
		if err != nil {
			return nil, err
		}
		roots, err := a.ScanRoots(ctx)
		if err != nil {
			return nil, err
		}
		return ScannersData{Scanners: sc, Roots: roots}, nil
	}
	return e.loadExt(ctx, page, section)
}

func (e *PageEffects) act(ctx context.Context, eff store.Effect) []any {
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	g := eff.Args
	res := PageActionResult{Page: g["page"], Section: g["section"], Op: g["op"], Field: g["field"]}
	a := e.API
	var err error
	switch g["op"] {
	case OpProjectAdd:
		_, err = a.AddProject(ctx, api.AddProject{Path: g["path"]})
	case OpProjectDel:
		err = a.RemoveProject(ctx, g["id"])
	case OpSkillToggle:
		res.Data, err = a.UpdateSkill(ctx, g["name"], g["enabled"] == "true")
	case OpSkillCreate:
		res.Data, err = a.CreateSkill(ctx, api.CreateSkill{Name: g["name"], Description: g["description"], Scope: g["scope"]})
	case OpSkillInstall:
		res.Data, err = a.InstallSkill(ctx, api.InstallSkill{URL: g["url"], Name: g["name"]})
	case OpMCPToggle:
		res.Data, err = a.PatchConfig(ctx, map[string]any{"mcp": map[string]any{g["name"]: map[string]any{"enabled": g["enabled"] == "true"}}})
	case OpMCPCreate:
		srv := api.MCPServer{Type: "local", Command: strings.Fields(g["target"])}
		if t := g["target"]; strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
			srv = api.MCPServer{Type: "remote", URL: t}
		}
		err = a.CreateMCP(ctx, api.CreateMCP{Name: g["name"], Server: srv})
	case OpConfigSet:
		var path []string
		if err = json.Unmarshal([]byte(g["path"]), &path); err == nil && len(path) > 0 {
			var val any
			switch {
			case g["kind"] == "bool":
				val = g["value"] == "true"
			case g["kind"] == "json" && g["value"] != "":
				err = json.Unmarshal([]byte(g["value"]), &val) // websearch and formatters
			case g["kind"] != "json" && g["value"] != "":
				val = g["value"]
			} // an empty value removes the key
			if err == nil {
				res.Data, err = a.PatchConfig(ctx, nestedPatch(path, val))
			}
		}
	default:
		err = errors.New("unknown page action " + g["op"])
	}
	if err != nil {
		res.Data = nil
		res.Err = dialogs.Redact(actionErr(err))
		res.Request = api.RequestLine(err)
		return []any{res}
	}
	// Reload what the write changed, so the page shows the Core's state.
	out := []any{res}
	if res.Section != "general" && res.Section != "appearance" {
		out = append(out, e.reload(ctx, res)...)
	}
	return out
}

// nestedPatch builds the merge patch that sets path to val; a nil val removes
// the key.
func nestedPatch(path []string, val any) map[string]any {
	if len(path) == 1 {
		return map[string]any{path[0]: val}
	}
	return map[string]any{path[0]: nestedPatch(path[1:], val)}
}

// reload re-reads the section of the page a write belongs to.
func (e *PageEffects) reload(ctx context.Context, res PageActionResult) []any {
	secs := []string{res.Section}
	if res.Page == PageCustomize && (res.Op == OpSkillToggle || res.Op == OpSkillCreate || res.Op == OpSkillInstall) {
		secs = []string{SecSkills}
	}
	if res.Page == PageCustomize && (res.Op == OpMCPToggle || res.Op == OpMCPCreate) {
		secs = []string{SecMCP}
	}
	var out []any
	for _, s := range secs {
		if data, err := e.load(ctx, res.Page, s, ""); err == nil {
			out = append(out, PageLoaded{Page: res.Page, Section: s, Data: data})
		}
	}
	return out
}

// actionErr is the message of a failed write: the Core's own message, or the
// unreachable-Core text.
func actionErr(err error) string {
	var ae *api.APIError
	if errors.As(err, &ae) {
		if ae.Message != "" {
			return ae.Message
		}
		return ae.Error()
	}
	return coreErr(err).Error()
}
