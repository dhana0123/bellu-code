package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/artifact"
	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/shell"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

// Deps are the collaborators of the core route handlers. The serve command
// builds them once; a nil optional field turns the matching routes into
// empty answers, never into a panic.
type Deps struct {
	Store       *session.Store
	Bus         *event.Bus
	Permissions *permission.Manager
	// Questions holds the questions turns ask the user. Nil lists none and
	// answers 404 to replies.
	Questions *question.Manager
	// Shells keeps the background shell commands. Nil serves none.
	Shells      *shell.Registry
	Config      *config.Snapshot
	Credentials *credential.Store
	Catalog     *catalog.Catalog
	Providers   *provider.Registry
	MCP         *mcp.Manager
	// OAuth signs in remote MCP servers. Nil answers 503 to the auth routes.
	OAuth *mcp.OAuth
	// IntelLogin signs in to Bellu Intel. Nil answers 503 to the intel
	// routes. IntelRedirectBase is the server's bound loopback base URL
	// (http://127.0.0.1:<port>); empty or non-loopback answers 409
	// callback_unreachable to intel.connect.start.
	IntelLogin        IntelLogin
	IntelRedirectBase string
	// Setup, VulnSource, OwnGraph and VulnGaps back /api/setup/* and
	// /api/vuln/*; nil answers 503. AssetID maps a project root to the asset
	// id the findings carry (vuln.gaps?root=); nil limits vuln.gaps to ?asset=.
	Setup      Setup
	VulnSource VulnSource
	OwnGraph   OwnGraph
	VulnGaps   VulnGaps
	AssetID    func(root string) (string, error)

	// Runner is the template of every session Runner. Store, Bus and
	// SessionID are filled in per session. Its Provider should be
	// RouteProviders(Providers). Instructions, MaxRetries and Compaction,
	// when nil, follow the current config.
	Runner agent.Deps

	// ProjectID is the project of the working directory; ProjectDir is its
	// root. Home is the user's home directory.
	ProjectID  string
	ProjectDir string
	Home       string

	// ConfigPath is the file PATCH /api/config edits. Empty means
	// <ProjectDir>/.bellu/bellu.jsonc.
	ConfigPath string
	// Reload reloads the config now. It is the fallback when the file
	// watcher has not picked up a PATCH within ConfigReloadWait.
	Reload func() error

	// HTTPClient fetches skill indexes and files; nil uses a default client.
	HTTPClient *http.Client
	// Skills lists skills. Nil discovers them from the skill folders.
	Skills func() skill.Result

	// CodeBuild runs the in-process code-graph build behind
	// POST /api/experimental/graph/code/build. Nil answers 503.
	CodeBuild CodeBuildFunc

	// Version is the build version reported by GET /api/info.
	Version string

	// Models resolves the Default_Model and the model of each turn. Nil
	// builds one over Config, Providers, Credentials and Catalog.
	Models *modelpick.Resolver

	// Snapshots records the project's work tree per step; nil disables file
	// tracking (revert then only hides messages).
	Snapshots *snapshot.Store
	// SnapshotsFor returns the snapshot store of a session folder other
	// than the project folder (a git worktree); nil uses Snapshots.
	SnapshotsFor func(dir string) *snapshot.Store
	// Worktrees manages the git worktrees of the project; nil turns the
	// worktree routes off (404).
	Worktrees *worktree.Manager
	// WorktreeBase holds the worktree folders of the other projects, one
	// folder per project id: <data>/worktree. Empty limits the worktree
	// routes to the current project.
	WorktreeBase string
	// Subagents runs the background subagents; nil lists none.
	Subagents Subagents
	// ScheduleWake tells the schedule runner that schedules changed; nil
	// leaves it to its next look at the store.
	ScheduleWake func()
	// Artifacts stores the artifacts of sessions; nil turns the artifact
	// routes and tool off.
	Artifacts *artifact.Manager
	// Plugins lists the plugins; nil lists none.
	Plugins Plugins
	// UploadDir holds the uploads of sessions, <data>/uploads, one folder
	// per session; empty turns upload File_Refs off (404).
	UploadDir string
}

// PatchConfig applies a merge patch to the config file and waits for the
// reload, as PATCH /api/config does. The serve command uses it to store
// vuln.graph_url.
func (c *Core) PatchConfig(patch map[string]any) error { return c.patchConfig(ConfigPatch(patch)) }

// ConfigReloadWait is how long PATCH /api/config waits for the watcher to
// load the written file before it reloads by itself.
var ConfigReloadWait = 1500 * time.Millisecond

// Core serves the core routes.
type Core struct {
	d Deps

	mu      sync.Mutex
	runners map[string]*agent.Runner

	resOnce sync.Once
	res     *modelpick.Resolver
}

// NewCore returns the handlers of the core routes over d.
func NewCore(d Deps) *Core {
	return &Core{d: d, runners: map[string]*agent.Runner{}}
}

// Handlers returns the handler of every core operation by operation id, for
// Mount.
func (c *Core) Handlers() map[string]Handler {
	return map[string]Handler{
		"session.list":            c.sessionList,
		"session.create":          c.sessionCreate,
		"session.get":             c.sessionGet,
		"session.update":          c.sessionUpdate,
		"session.delete":          c.sessionDelete,
		"session.fork":            c.sessionFork,
		"session.revert":          c.sessionRevert,
		"session.unrevert":        c.sessionUnrevert,
		"session.diff":            c.sessionDiff,
		"session.file":            c.sessionFile,
		"session.upload":          c.sessionUpload,
		"fs.find":                 c.fsFind,
		"session.tree":            c.sessionTree,
		"project.list":            c.projectList,
		"project.create":          c.projectCreate,
		"project.update":          c.projectUpdate,
		"project.delete":          c.projectDelete,
		"fs.dirs":                 c.fsDirs,
		"skill.create":            c.skillCreate,
		"skill.file.get":          c.skillFileGet,
		"skill.file.update":       c.skillFileUpdate,
		"session.shell":           c.sessionShell,
		"composer.status":         c.composerStatus,
		"session.context":         c.sessionContext,
		"session.stats":           c.sessionStats,
		"session.export":          c.sessionExport,
		"session.system":          c.sessionSystem,
		"session.model_messages":  c.sessionModelMessages,
		"session.prompt":          c.sessionPrompt,
		"session.interrupt":       c.sessionInterrupt,
		"session.resume":          c.sessionResume,
		"session.compact":         c.sessionCompact,
		"inbox.list":              c.inboxList,
		"worktree.list":           c.worktreeList,
		"worktree.create":         c.worktreeCreate,
		"worktree.remove":         c.worktreeRemove,
		"worktree.finish":         c.worktreeFinish,
		"session.directory":       c.sessionDirectory,
		"session.background":      c.sessionBackground,
		"shell.list":              c.shellList,
		"shell.get":               c.shellGet,
		"shell.output":            c.shellOutput,
		"shell.kill":              c.shellKill,
		"session.summary":         c.sessionSummary,
		"message.feedback.set":    c.messageFeedbackSet,
		"message.feedback.delete": c.messageFeedbackDelete,
		"message.feedback.list":   c.messageFeedbackList,
		"schedule.create":         c.scheduleCreate,
		"schedule.list":           c.scheduleList,
		"schedule.get":            c.scheduleGet,
		"schedule.pause":          c.schedulePause,
		"schedule.resume":         c.scheduleResume,
		"schedule.delete":         c.scheduleDelete,
		"artifact.list":           c.artifactList,
		"artifact.get":            c.artifactGet,
		"artifact.file":           c.artifactFile,
		"artifact.preview":        c.artifactPreview,
		"artifact.delete":         c.artifactDelete,
		"plugin.list":             c.pluginList,
		"inbox.update":            c.inboxUpdate,
		"inbox.cancel":            c.inboxCancel,
		"message.list":            c.messageList,
		"permission.list":         c.permissionList,
		"permission.reply":        c.permissionReply,
		"permission.rule.list":    c.permissionRuleList,
		"permission.rule.create":  c.permissionRuleCreate,
		"permission.rule.update":  c.permissionRuleUpdate,
		"permission.rule.delete":  c.permissionRuleDelete,
		"question.list":           c.questionList,
		"question.reply":          c.questionReply,
		"question.dismiss":        c.questionDismiss,
		"config.get":              c.configGet,
		"config.update":           c.configUpdate,
		"provider.list":           c.providerList,
		"credential.set":          c.credentialSet,
		"credential.delete":       c.credentialDelete,
		"model.list":              c.modelList,
		"model.default":           c.modelDefault,
		"agent.list":              c.agentList,
		"mcp.list":                c.mcpList,
		"mcp.create":              c.mcpCreate,
		"mcp.delete":              c.mcpDelete,
		"mcp.connect":             c.mcpConnect,
		"mcp.disconnect":          c.mcpDisconnect,
		"mcp.resource.list":       c.mcpResourceList,
		"mcp.auth.start":          c.mcpAuthStart,
		"mcp.auth.callback":       c.mcpAuthCallback,
		"mcp.auth.remove":         c.mcpAuthRemove,
		"intel.connect.start":     c.intelStart,
		"intel.callback":          c.intelCallback,
		"intel.device.start":      c.intelDeviceStart,
		"intel.device.poll":       c.intelDevicePoll,
		"intel.status":            c.intelStatus,
		"intel.disconnect":        c.intelDisconnect,
		"setup.status":            c.setupStatus,
		"setup.finish":            c.setupFinish,
		"setup.intel.skip":        c.setupIntelSkip,
		"setup.dismiss":           c.setupDismiss,
		"vuln.source":             c.vulnSource,
		"vuln.graph.get":          c.vulnGraphGet,
		"vuln.graph.test":         c.vulnGraphTest,
		"vuln.graph.save":         c.vulnGraphSave,
		"vuln.graph.remove":       c.vulnGraphRemove,
		"vuln.gaps":               c.vulnGaps,
		"skill.list":              c.skillList,
		"skill.update":            c.skillUpdate,
		"command.list":            c.commandList,
		"session.skill":           c.sessionSkill,
		"session.command":         c.sessionCommand,
		"skill.index":             c.skillIndex,
		"skill.install":           c.skillInstall,
		"codegraph.build":         c.codegraphBuild,
		"info.get":                c.infoGet,
		"event.subscribe":         c.eventSubscribe,
	}
}

// MountCore registers the core operations of the table on mux, and the
// API_Contract at GET /openapi.json.
func (c *Core) MountCore(mux *http.ServeMux, auth func(http.Handler) http.Handler) error {
	if err := Mount(mux, Ops(), c.Handlers(), auth); err != nil {
		return err
	}
	var terminal http.Handler = http.HandlerFunc(c.sessionTerminal)
	if auth != nil {
		terminal = auth(terminal)
	}
	mux.Handle(TerminalPath, terminal)
	MountOpenAPI(mux, auth)
	return nil
}

// resolver returns the model resolver of the core.
func (c *Core) resolver() *modelpick.Resolver {
	c.resOnce.Do(func() {
		if c.d.Models != nil {
			c.res = c.d.Models
			return
		}
		in := modelpick.Inputs{Config: c.cfg, Providers: c.d.Providers, Models: c.models}
		if c.d.Credentials != nil {
			in.Credentials = c.d.Credentials
		}
		c.res = modelpick.New(in)
	})
	return c.res
}

// snapshotsFor returns the snapshot store of a session folder; "" is the
// project folder.
func (c *Core) snapshotsFor(dir string) *snapshot.Store {
	if dir != "" && c.d.SnapshotsFor != nil {
		if s := c.d.SnapshotsFor(dir); s != nil {
			return s
		}
	}
	return c.d.Snapshots
}

// reverter undoes and redoes file changes of a session, in the folder the
// session works in now.
func (c *Core) reverter(ctx context.Context, id string) *agent.Reverter {
	dir := ""
	if s, err := c.d.Store.GetSession(ctx, id); err == nil {
		dir = s.Directory
	}
	return &agent.Reverter{Store: c.d.Store, Snap: c.snapshotsFor(dir), Wake: func(id string) {
		if r, ok := c.existingRunner(id); ok {
			_ = r.Wake()
		}
	}}
}

// cfg returns the current config.
func (c *Core) cfg() config.Config {
	if c.d.Config == nil {
		return config.Default()
	}
	return c.d.Config.Current().Config
}

// std adds the statuses every non-public route can return.
func std(extra ...int) []int {
	set := map[int]bool{http.StatusUnauthorized: true, http.StatusInternalServerError: true}
	for _, s := range extra {
		set[s] = true
	}
	out := make([]int, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Ints(out)
	return out
}

// declare is Declare with the standard error statuses added.
func declare(ops ...contract.Op) {
	for i := range ops {
		if !ops[i].Public {
			ops[i].Errors = std(ops[i].Errors...)
		}
	}
	Declare(ops...)
}

// DataList is the envelope of every list response.
type DataList[T any] struct {
	Data []T `json:"data"`
}

func list[T any](items []T) DataList[T] {
	if items == nil {
		items = []T{}
	}
	return DataList[T]{Data: items}
}

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func ok(w http.ResponseWriter, status int, v any) error {
	writeJSON(w, status, v)
	return nil
}

func invalid(path, reason string) error {
	return &ValidationError{Message: path + ": " + reason, Fields: []FieldError{{Path: path, Reason: reason}}}
}

// RouteProviders returns a provider that sends each request to the provider
// named by the "provider/model" prefix of Request.Model and strips that
// prefix. It is the Provider of the session runners.
func RouteProviders(reg *provider.Registry) provider.Provider { return router{reg} }

// runner returns the runner of a session, creating it on first use.
func (c *Core) runner(id string) *agent.Runner {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.runners[id]; ok {
		return r
	}
	d := c.d.Runner
	d.Store, d.Bus, d.SessionID = c.d.Store, c.d.Bus, id
	if d.ResolveRefs == nil {
		d.ResolveRefs = c.resolvePromptRefs
	}
	if d.Provider == nil && c.d.Providers != nil {
		d.Provider = RouteProviders(c.d.Providers)
	}
	cfg := c.cfg()
	if d.MaxRetries == nil && cfg.Runtime != nil {
		d.MaxRetries = cfg.Runtime.MaxRetries
	}
	if d.Compaction == nil && cfg.Compaction != nil {
		cs := agent.DefaultCompaction
		if cfg.Compaction.Auto != nil {
			cs.Auto = *cfg.Compaction.Auto
		}
		if r := cfg.Compaction.ReserveTokens; r != nil {
			if n, ok := r.Tokens(); ok {
				cs.Reserve = &agent.Reserve{Tokens: n}
			} else if p, ok := r.Percent(); ok {
				cs.Reserve = &agent.Reserve{Percent: p}
			}
		}
		if cfg.Compaction.KeepTokens != nil {
			cs.KeepTokens = *cfg.Compaction.KeepTokens
		}
		if cfg.Compaction.Precompute != nil {
			cs.Precompute = *cfg.Compaction.Precompute
		}
		d.Compaction = &cs
	}
	if d.Instructions == nil {
		d.Instructions = c.instructions
	}
	if d.Environment == nil {
		d.Environment = func() agent.Environment { return c.environmentOf(id) }
	}
	if d.Snapshots == nil {
		d.Snapshots = c.d.Snapshots
	}
	if d.SnapshotsFor == nil {
		d.SnapshotsFor = c.d.SnapshotsFor
	}
	r := agent.NewRunner(d)
	c.runners[id] = r
	return r
}

// existingRunner returns the runner of a session without creating one.
func (c *Core) existingRunner(id string) (*agent.Runner, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.runners[id]
	return r, ok
}

func (c *Core) busy(id string) bool {
	r, ok := c.existingRunner(id)
	return ok && r.Busy()
}

func (c *Core) dropRunner(id string) {
	c.mu.Lock()
	delete(c.runners, id)
	c.mu.Unlock()
}

// InstructionFiles discovers the project instruction files of the working
// directory with the current config. Subagent runners use it too.
func (c *Core) InstructionFiles() []agent.InstructionFile { return c.instructions() }

// Environment describes the working directory and project of the
// sessions, for the environment instruction entry.
func (c *Core) Environment() agent.Environment {
	return agent.DetectEnvironment(c.d.ProjectDir, c.d.ProjectDir)
}

// environmentOf describes the folder a session works in: its worktree when
// it was switched to one, else the project folder.
func (c *Core) environmentOf(id string) agent.Environment {
	if c.d.Store != nil {
		if s, err := c.d.Store.GetSession(context.Background(), id); err == nil {
			if root := c.sessionRoot(s); root != c.d.ProjectDir {
				return agent.DetectEnvironment(root, c.d.ProjectDir)
			}
		}
	}
	return c.Environment()
}

// instructions discovers the project instruction files of the working
// directory with the current config.
func (c *Core) instructions() []agent.InstructionFile {
	if c.d.ProjectDir == "" {
		return nil
	}
	cfg := c.cfg()
	files, _ := agent.DiscoverInstructions(agent.InstructionOptions{
		Start: c.d.ProjectDir, Root: c.d.ProjectDir,
		Home: c.d.Home, GlobalDir: globalDir(c.d.Home),
		Configured: cfg.Instructions,
	})
	return files
}

func globalDir(home string) string {
	if home == "" {
		return ""
	}
	return config.GlobalDir(home)
}

// configFile is the file PATCH /api/config edits.
func (c *Core) configFile() string {
	if c.d.ConfigPath != "" {
		return c.d.ConfigPath
	}
	return filepath.Join(c.d.ProjectDir, ".bellu", "bellu.jsonc")
}

// splitRef splits "provider/model#variant" into provider and model ids.
func splitRef(ref string) (providerID, modelID string, ok bool) {
	if i := strings.IndexByte(ref, '#'); i >= 0 {
		ref = ref[:i]
	}
	i := strings.IndexByte(ref, '/')
	if i <= 0 || i == len(ref)-1 {
		return "", "", false
	}
	return ref[:i], ref[i+1:], true
}

// writeFileAtomic replaces path with data through a temporary file.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bellu-config-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// notFound is an error that Classify reports as not_found.
type notFoundError struct{ what string }

func (e notFoundError) Error() string        { return e.what + " not found" }
func (e notFoundError) Is(target error) bool { return target == session.ErrNotFound }

func notFound(what string) error { return notFoundError{what} }
