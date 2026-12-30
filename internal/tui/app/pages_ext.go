package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// redact removes credentials from a message before it is shown.
func redact(s string) string { return dialogs.Redact(s) }

// Sections of the Web_App pages of Requirement 21.125 to 21.151.
const (
	// SecMore is the findings section a "Load more" request fills; its rows are
	// appended to the loaded ones.
	SecMore = "more"
	// SecAIBOM and SecCloudBOM are the BOM tabs besides the SBOM tab.
	SecAIBOM    = "ai"
	SecCloudBOM = "cloud"
	// SecPlugins and SecRules are Customize sections.
	SecPlugins = "plugins"
	SecRules   = "rules"
)

// Ops of EffPageAction that task 22.10 adds.
const (
	OpFindingStatus  = "finding_status"   // id, status
	OpScanProject    = "scan_project"     // path, force
	OpScanJob        = "scan_job"         // kind, target
	OpScanCancel     = "scan_cancel"      // id
	OpAutoScan       = "auto_scan"        // path, on
	OpRootAdd        = "root_add"         // path
	OpRootDel        = "root_del"         // path
	OpMCPAuth        = "mcp_auth"         // name
	OpSkillFileRead  = "skill_file_read"  // name
	OpSkillFileWrite = "skill_file_write" // name, text
)

// Effect kinds that task 22.10 adds, run through Runner.Custom.
const (
	// EffScanFollow reads the event stream of a scan for a few seconds (args:
	// id, after) and answers ScanFollowed. The page issues it again until the
	// scan is done.
	EffScanFollow store.EffectKind = "scan_follow"
	// EffMCPAuthWait reads the MCP servers every 2 s for a few seconds (args:
	// name) and answers MCPAuthPolled.
	EffMCPAuthWait store.EffectKind = "mcp_auth_wait"
	// EffSetupStatus reads GET /api/setup/status and answers SetupLoaded.
	EffSetupStatus store.EffectKind = "setup_status"
	// EffSidebarProjects reads GET /api/project for the sidebar and answers
	// SidebarProjectsLoaded.
	EffSidebarProjects store.EffectKind = "sidebar_projects"
	// EffSidebarSessions reads the sessions of one project (args: project_id)
	// and answers SidebarSessionsLoaded.
	EffSidebarSessions store.EffectKind = "sidebar_sessions"
	// EffSidebarNewSession creates a session in a project (args: project_id)
	// and answers SidebarSessionCreated.
	EffSidebarNewSession store.EffectKind = "sidebar_new_session"
)

// Windows of the polling effects.
const (
	// ScanFollowWindow is how long one EffScanFollow reads the stream.
	ScanFollowWindow = 4 * time.Second
	// MCPAuthWindow is how long one EffMCPAuthWait polls.
	MCPAuthWindow = 6 * time.Second
	mcpAuthEvery  = 2 * time.Second
)

// FindingsLoaded is the data of a findings load of the extension: one page, and
// the generation (the effect arg `gen`) the page answers, so that a page
// of an older filter set can be dropped.
type FindingsLoaded struct {
	Page api.FindingsPage
	Gen  string
}

// ScanFollowed is the answer of EffScanFollow. Err and Request are set when the
// stream could not be read.
type ScanFollowed struct {
	ID       string
	Progress api.ScanProgress
	Err      string
	Request  string
}

// MCPAuthPolled is the answer of EffMCPAuthWait: the servers as read and the
// auth state of the named one.
type MCPAuthPolled struct {
	Name string
	Auth string // "required", "authorized" or "none"
	Err  string
}

// SetupLoaded is the answer of EffSetupStatus.
type SetupLoaded struct {
	Status  api.SetupStatus
	Err     string
	Request string
	// Vuln is the vulnerability source kind ("basic", "hosted", "own"), ""
	// when the Core does not report it.
	Vuln string
	// IntelEmail is the Bellu Intel account while it is the source.
	IntelEmail string
}

// SidebarProjectsLoaded is the answer of EffSidebarProjects.
type SidebarProjectsLoaded struct {
	Projects []api.Project
	Err      string
	Request  string
}

// SidebarSessionsLoaded is the answer of EffSidebarSessions.
type SidebarSessionsLoaded struct {
	ProjectID string
	Sessions  []wire.SessionInfo
	Err       string
	Request   string
}

// SidebarSessionCreated is the answer of EffSidebarNewSession.
type SidebarSessionCreated struct {
	ProjectID string
	Session   wire.SessionInfo
	Err       string
	Request   string
}

// PageExtAPI is the part of *api.Client the effects of task 22.10 use.
// *api.Client satisfies it. RegisterPageEffects installs them when its API
// also implements this interface.
type PageExtAPI interface {
	Findings(ctx context.Context, q api.FindingsQuery) (api.FindingsPage, error)
	SetFindingStatus(ctx context.Context, id, status, reason string) (api.Finding, error)
	BOMDoc(ctx context.Context, kind string) (api.BOMDocument, error)
	StartScan(ctx context.Context, in api.ScanRequest) (api.ScanJob, error)
	StartProjectScan(ctx context.Context, directory string, force bool, engines ...string) (api.ProjectScan, error)
	CancelScan(ctx context.Context, id string) (api.ScanJob, error)
	ScanEvents(ctx context.Context, id string, after uint64, window time.Duration) (api.ScanProgress, error)
	SetAutoScan(ctx context.Context, path string, on bool) (api.ScanRoot, error)
	AddScanRoot(ctx context.Context, path string) (api.ScanRoot, error)
	RemoveScanRoot(ctx context.Context, path string) error
	ScanRoots(ctx context.Context) (api.ScanRootPage, error)
	Scanners(ctx context.Context) (api.ScannerPage, error)
	Plugins(ctx context.Context) ([]api.PluginStatus, error)
	Config(ctx context.Context) (api.Config, error)
	MCP(ctx context.Context) ([]api.MCPStatus, error)
	MCPAuth(ctx context.Context, name string) (api.MCPAuthStart, error)
	SkillFile(ctx context.Context, name string) (api.SkillFile, error)
	WriteSkillFile(ctx context.Context, name, text string) (api.SkillInfo, error)
	SetupStatus(ctx context.Context) (api.SetupStatus, error)
	Projects(ctx context.Context) ([]api.Project, error)
	Sessions(ctx context.Context, projectID string) ([]wire.SessionInfo, error)
	CreateSession(ctx context.Context, in api.CreateSession) (wire.SessionInfo, error)
}

var _ PageExtAPI = (*api.Client)(nil)

// ---- effects run at program start ----

var startReg = struct {
	mu   sync.RWMutex
	list []func() []store.Effect
}{}

// RegisterStartEffects adds a function whose effects run once when the program
// starts, after the session list request. Call it from an init function.
func RegisterStartEffects(fn func() []store.Effect) {
	if fn == nil {
		panic("app: RegisterStartEffects: nil function")
	}
	startReg.mu.Lock()
	startReg.list = append(startReg.list, fn)
	startReg.mu.Unlock()
}

func startEffects() []store.Effect {
	startReg.mu.RLock()
	list := startReg.list
	startReg.mu.RUnlock()
	var out []store.Effect
	for _, fn := range list {
		out = append(out, fn()...)
	}
	return out
}

// ---- registration ----

// registerPageExt puts the effects of task 22.10 around the page effects of e.
// A load or write of a page that the extension does not know goes on to e.
func registerPageExt(r *Runner, e *PageEffects) {
	x, ok := e.API.(PageExtAPI)
	if !ok {
		return
	}
	fx := &pageExt{PageEffects: e, api: x}
	baseLoad, baseAct := r.Custom[EffPageLoad], r.Custom[EffPageAction]
	r.Custom[EffPageLoad] = func(ctx context.Context, eff store.Effect) []any {
		if out, ok := fx.loadEff(ctx, eff); ok {
			return out
		}
		return baseLoad(ctx, eff)
	}
	r.Custom[EffPageAction] = func(ctx context.Context, eff store.Effect) []any {
		if out, ok := fx.actEff(ctx, eff); ok {
			return out
		}
		return baseAct(ctx, eff)
	}
	r.Custom[EffScanFollow] = fx.follow
	r.Custom[EffMCPAuthWait] = fx.authWait
	r.Custom[EffSetupStatus] = fx.setup
	r.Custom[EffSidebarProjects] = fx.sidebarProjects
	r.Custom[EffSidebarSessions] = fx.sidebarSessions
	r.Custom[EffSidebarNewSession] = fx.sidebarNew
}

type pageExt struct {
	*PageEffects
	api PageExtAPI
}

// findingsQuery reads the filters of a findings load from the effect args.
// Without a sort it asks for `-last_seen`, and without a limit for 500
// (Requirement 21.126).
func findingsQuery(g map[string]string) api.FindingsQuery {
	q := api.FindingsQuery{
		Severity: g["severity"], Status: g["status"], Type: g["type"], Category: g["category"],
		Source: g["source"], Asset: g["asset"], Sort: g["sort"], Cursor: g["cursor"], Limit: FindingsPageLimit,
	}
	if q.Sort == "" {
		q.Sort = "-last_seen"
	}
	return q
}

// FindingsPageLimit is the page size of the findings page (Requirement 21.126).
const FindingsPageLimit = 500

func (x *pageExt) loadEff(ctx context.Context, eff store.Effect) ([]any, bool) {
	g := eff.Args
	page, section := g["page"], g["section"]
	switch {
	case page == PageFindings:
	case page == PageBOM && (section == SecAIBOM || section == SecCloudBOM):
	default:
		return nil, false
	}
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	var data any
	var err error
	if page == PageFindings {
		var pg api.FindingsPage
		pg, err = x.api.Findings(ctx, findingsQuery(g))
		data = FindingsLoaded{Page: pg, Gen: g["gen"]}
	} else {
		data, err = x.api.BOMDoc(ctx, section)
	}
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, true
		}
		return []any{failed(page, section, err)}, true
	}
	return []any{PageLoaded{Page: page, Section: section, Data: data}}, true
}

// loadExt loads the sections that only the extension knows: the Customize
// plugins (and the hooks they list) and the rules of the configuration. It is
// also the path of the reload after a write.
func (e *PageEffects) loadExt(ctx context.Context, page, section string) (any, error) {
	if page == PageCustomize {
		switch section {
		case SecPlugins:
			return e.API.Plugins(ctx)
		case SecRules:
			return e.API.Config(ctx)
		}
	}
	return nil, errors.New("unknown page section " + page + "/" + section)
}

func (x *pageExt) actEff(ctx context.Context, eff store.Effect) ([]any, bool) {
	g := eff.Args
	switch g["op"] {
	case OpFindingStatus, OpScanProject, OpScanJob, OpScanCancel, OpAutoScan, OpRootAdd, OpRootDel,
		OpMCPAuth, OpSkillFileRead, OpSkillFileWrite:
	default:
		return nil, false
	}
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	res := PageActionResult{Page: g["page"], Section: g["section"], Op: g["op"], Field: g["field"]}
	var err error
	a := x.api
	switch g["op"] {
	case OpFindingStatus:
		res.Data, err = a.SetFindingStatus(ctx, g["id"], g["status"], g["reason"])
	case OpScanProject:
		var engines []string
		if e := g["engines"]; e != "" {
			engines = strings.Split(e, ",")
		}
		res.Data, err = a.StartProjectScan(ctx, g["path"], g["force"] == "true", engines...)
	case OpScanJob:
		res.Data, err = a.StartScan(ctx, api.ScanRequest{Kind: g["kind"], TargetType: "repository", TargetID: g["target"]})
	case OpScanCancel:
		res.Data, err = a.CancelScan(ctx, g["id"])
	case OpAutoScan:
		res.Data, err = a.SetAutoScan(ctx, g["path"], g["on"] == "true")
	case OpRootAdd:
		_, err = a.AddScanRoot(ctx, g["path"])
	case OpRootDel:
		err = a.RemoveScanRoot(ctx, g["path"])
	case OpMCPAuth:
		res.Data, err = a.MCPAuth(ctx, g["name"])
	case OpSkillFileRead:
		res.Data, err = a.SkillFile(ctx, g["name"])
	case OpSkillFileWrite:
		res.Data, err = a.WriteSkillFile(ctx, g["name"], g["text"])
	}
	if err != nil {
		res.Data, res.Err, res.Request = nil, redact(actionErr(err)), api.RequestLine(err)
		return []any{res}, true
	}
	out := []any{res}
	switch g["op"] {
	case OpRootAdd, OpRootDel, OpAutoScan, OpScanCancel:
		// The page shows the roots the Core now lists.
		if d, err := x.scannersData(ctx); err == nil {
			out = append(out, PageLoaded{Page: PageScanners, Data: d})
		}
	case OpSkillFileWrite:
		if data, err := x.PageEffects.load(ctx, PageCustomize, SecSkills, ""); err == nil {
			out = append(out, PageLoaded{Page: PageCustomize, Section: SecSkills, Data: data})
		}
	}
	return out, true
}

func (x *pageExt) scannersData(ctx context.Context) (ScannersData, error) {
	sc, err := x.api.Scanners(ctx)
	if err != nil {
		return ScannersData{}, err
	}
	roots, err := x.api.ScanRoots(ctx)
	if err != nil {
		return ScannersData{}, err
	}
	return ScannersData{Scanners: sc, Roots: roots}, nil
}

func (x *pageExt) follow(ctx context.Context, eff store.Effect) []any {
	after, _ := strconv.ParseUint(eff.Args["after"], 10, 64)
	ctx, cancel := context.WithTimeout(ctx, ScanFollowWindow+PageTimeout)
	defer cancel()
	p, err := x.api.ScanEvents(ctx, eff.Args["id"], after, ScanFollowWindow)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{ScanFollowed{ID: eff.Args["id"], Err: redact(actionErr(err)), Request: api.RequestLine(err)}}
	}
	return []any{ScanFollowed{ID: eff.Args["id"], Progress: p}}
}

func (x *pageExt) authWait(ctx context.Context, eff store.Effect) []any {
	name := eff.Args["name"]
	end := time.Now().Add(MCPAuthWindow)
	for {
		c, cancel := pageCtx(ctx)
		list, err := x.api.MCP(c)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return []any{MCPAuthPolled{Name: name, Err: redact(actionErr(err))}}
		}
		for _, s := range list {
			if s.Name == name && s.Auth != "required" {
				return []any{PageLoaded{Page: PageCustomize, Section: SecMCP, Data: list}, MCPAuthPolled{Name: name, Auth: s.Auth}}
			}
		}
		if time.Now().Add(mcpAuthEvery).After(end) {
			return []any{MCPAuthPolled{Name: name, Auth: "required"}}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(mcpAuthEvery):
		}
	}
}

func (x *pageExt) setup(ctx context.Context, _ store.Effect) []any {
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	st, err := x.api.SetupStatus(ctx)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{SetupLoaded{Err: redact(actionErr(err)), Request: api.RequestLine(err)}}
	}
	out := SetupLoaded{Status: st}
	if vs, ok := x.api.(interface {
		VulnSource(context.Context) (api.VulnSource, error)
	}); ok {
		if src, err := vs.VulnSource(ctx); err == nil {
			out.Vuln = src.Kind
		}
	}
	if out.Vuln == "hosted" {
		if is, ok := x.api.(interface {
			IntelStatus(context.Context) (api.IntelStatus, error)
		}); ok {
			if st, err := is.IntelStatus(ctx); err == nil && st.Connected {
				out.IntelEmail = st.Email
			}
		}
	}
	return []any{out}
}

func (x *pageExt) sidebarProjects(ctx context.Context, _ store.Effect) []any {
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	list, err := x.api.Projects(ctx)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{SidebarProjectsLoaded{Err: redact(actionErr(err)), Request: api.RequestLine(err)}}
	}
	return []any{SidebarProjectsLoaded{Projects: list}}
}

func (x *pageExt) sidebarSessions(ctx context.Context, eff store.Effect) []any {
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	id := eff.Args["project_id"]
	list, err := x.api.Sessions(ctx, id)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{SidebarSessionsLoaded{ProjectID: id, Err: redact(actionErr(err)), Request: api.RequestLine(err)}}
	}
	return []any{SidebarSessionsLoaded{ProjectID: id, Sessions: list}}
}

func (x *pageExt) sidebarNew(ctx context.Context, eff store.Effect) []any {
	ctx, cancel := pageCtx(ctx)
	defer cancel()
	id := eff.Args["project_id"]
	s, err := x.api.CreateSession(ctx, api.CreateSession{ProjectID: id})
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return []any{SidebarSessionCreated{ProjectID: id, Err: redact(actionErr(err)), Request: api.RequestLine(err)}}
	}
	return []any{SidebarSessionCreated{ProjectID: id, Session: s}}
}
