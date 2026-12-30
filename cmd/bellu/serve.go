package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	apigraph "github.com/dhana0123/bellu-code/internal/api/graph"
	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgkey"
	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/artifact"
	"github.com/dhana0123/bellu-code/internal/core/catalog"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/format"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/plugin"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	providerall "github.com/dhana0123/bellu-code/internal/core/provider/all"
	providerbellu "github.com/dhana0123/bellu-code/internal/core/provider/bellu"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/dhana0123/bellu-code/internal/core/schedule"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/shell"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/core/worktree"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/lens"
	"github.com/dhana0123/bellu-code/internal/logx"
	"github.com/dhana0123/bellu-code/internal/mcptoken"
	"github.com/dhana0123/bellu-code/internal/overlay"
	"github.com/dhana0123/bellu-code/internal/sdnotify"
	"github.com/dhana0123/bellu-code/internal/server"
	"github.com/dhana0123/bellu-code/internal/server/routes"
	"github.com/dhana0123/bellu-code/internal/webui"
)

// version is the build version reported by GET /api/info.
var version = "dev"

// serve runs the whole server in this process: core routes, the copied bellud
// routes, the Event_Stream and the static app, on one port.
func serve(args []string, stdout io.Writer) error {
	return serveContext(context.Background(), true, args, stdout)
}

// serveContext is serve with an outer context. The server stops when parent
// ends. handleSignals installs the SIGINT/SIGTERM handler; an embedded server
// started by `bellu tui` leaves the signals to the terminal guard.
func serveContext(parent context.Context, handleSignals bool, args []string, stdout io.Writer) error {
	logger := logx.New(os.Stderr)
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	hostname := fs.String("hostname", "", "listen hostname")
	port := fs.Int("port", -1, "listen port")
	fs.SetOutput(io.Discard) // the dispatcher prints the error and the help
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if fs.NArg() > 0 {
		return usagef("unexpected argument %q", fs.Arg(0))
	}
	if *port < -1 || *port > 65535 {
		return usagef("invalid port %d", *port)
	}

	projectDir, err := os.Getwd()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	// Old folders and sessions are migrated before the config loads and before
	// bellu.db opens. A failure is logged and never stops the start.
	runMigration(projectDir, home)
	parity := parityFromEnv(os.Getenv) // nil unless BELLU_PARITY_PROVIDER=fake
	if err := parity.defaultModel(os.Getenv, os.Setenv); err != nil {
		return err
	}
	cfgOpts := coreconfig.Options{Project: projectDir, Home: home}
	snap, err := coreconfig.Startup(cfgOpts, os.Stderr)
	if err != nil {
		return errors.New("invalid configuration")
	}

	hostSet := false
	cfg := listenConfig(snap.Current().Config, os.Getenv("BELLU_WEB_DIST"))
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "hostname" {
			hostSet = true
		}
	})
	if hostSet {
		if strings.TrimSpace(*hostname) == "" {
			return usagef("invalid empty hostname")
		}
		cfg.Hostname = *hostname
	}
	if *port >= 0 {
		cfg.Port = *port
	}
	for _, w := range cfg.Warnings() {
		logger.Println("warning:", w)
	}

	table := routes.MustLoadEmbedded()
	// Fails the start when BELLU_WEB_DIST is set but unreadable (no fallback).
	web, err := webui.New(webui.Options{Dir: cfg.WebDist})
	if err != nil {
		return err
	}

	// Core state: one database, one event bus, one credential store.
	dataDir := filepath.Join(home, ".local", "share", "bellu")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	db, err := session.Open(context.Background(), filepath.Join(dataDir, "bellu.db"))
	if err != nil {
		return err
	}
	// The project row of the working directory; its id comes from the root, so
	// restarts find the same row.
	bus := event.New()
	store := session.NewStore(db, bus)
	// AddProject reopens the project when it was closed.
	proj, _, err := store.AddProject(context.Background(), projectDir, filepath.Base(projectDir))
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create project: %w", err)
	}
	projectID := proj.ID
	creds := credential.Open(dataDir)
	liveConfig := func() coreconfig.Config { return snap.Current().Config }
	// A provider key may also come from its environment variables.
	// The catalog is built below; its env list is read lazily.
	var cat *catalog.Catalog
	catalogEnv := func(id string) []string {
		if cat == nil {
			return nil
		}
		return cat.Snapshot()[id].Env
	}
	creds.SetEnv(keyEnv(liveConfig, catalogEnv), os.Getenv)
	cur := snap.Current().Config
	var catURL string
	if cur.Endpoints != nil {
		catURL = cur.Endpoints.Catalog
	}
	cat, err = catalog.New(catalog.Options{URL: catURL, CacheDir: filepath.Join(dataDir, "catalog"), Logger: log.New(os.Stderr, "", log.LstdFlags)})
	if err != nil {
		_ = db.Close()
		return err
	}
	reg, err := newProviders(liveConfig, creds, cat)
	if err == nil {
		err = parity.registerProvider(reg)
	}
	if err != nil {
		_ = db.Close()
		return err
	}
	// Hook handlers are compiled in and registered here, once, before any
	// session runs.
	hooks := &hook.Runner{Logger: logger.Printf}
	registerHooks(hooks)
	pm := permission.New(bus, cur.Permissions)
	pm.Hooks = hooks
	// Questions a turn asks the user; pending ones live in memory only.
	qm := question.New(bus)
	// "Allow always" approvals are saved per project in the session database.
	pm.SetRuleStore(permission.FromStore(store))
	// OAuth sign-in of remote MCP servers; its Redirect is set once the
	// listener is bound (see below).
	mcpOAuth := &mcp.OAuth{Store: creds}
	mcpm := mcp.New(mcp.Options{Publisher: bus, Dir: projectDir, OAuth: mcpOAuth})
	// Plugins are local programs from the config; they add tools (offered
	// like MCP tools) and take part in hook points.
	// A plugin's config layer (agents, providers, models, MCP servers, ...)
	// takes effect through a config reload; reloads run one at a time.
	layerReload := make(chan struct{}, 1)
	provider.Version = version
	plugins := plugin.New(plugin.Options{Publisher: bus, Dir: projectDir, Version: version, Logf: logger.Printf,
		Asker: pluginAsker{store: store, perms: pm}, Providers: reg,
		OnLayers: func() {
			select {
			case layerReload <- struct{}{}:
			default:
			}
		}})
	plugins.Register(hooks)

	cur = snap.Current().Config
	var allowed []string
	if cur.Paths != nil {
		allowed = cur.Paths.Allowed
	}
	paths, err := tool.NewPaths(projectDir, allowed)
	if err != nil {
		_ = db.Close()
		return err
	}
	current := func() coreconfig.Config { return snap.Current().Config }
	skills := func() skill.Result {
		return skill.Discover(skill.Folders(home, projectDir, current().Skills, append([]skill.FolderOpt{skill.WithBuiltins(), skill.WithCache(skill.CacheDir(home))}, plugins.SkillFolders()...)...))
	}
	// Background shell commands. The completion Notifier is wired with the
	// session cleanup in a later task; until then it is nil.
	shells := shell.New("", bus, nil)
	builtins := tool.Builtin{Shells: shells, Paths: paths, Skills: tool.NewEnabledSkills(skills, func() []string { return current().DisabledSkills }), Questions: qm, Hooks: hooks}
	// Web search asks the user once which backend may be used and stores
	// the answer in the app settings.
	builtins.Search = newWebSearch(current, creds, store, qm)
	// Tool output over the configured limits is cut; the full text is saved
	// under the data folder, where the read tool may open it without asking.
	spillDir := filepath.Join(dataDir, tool.SpillFolder)
	if err := paths.AddReadable(spillDir); err != nil {
		_ = db.Close()
		return err
	}
	spill := func() tool.Spill {
		lines, bytes := current().ToolOutputLimits()
		return tool.Spill{Dir: spillDir, MaxLines: lines, MaxBytes: bytes}
	}
	toolbox := &agent.Toolbox{Permissions: pm, Output: spill, Hooks: hooks}
	// A session switched to a git worktree works in that folder: its file
	// tools resolve paths there and its snapshots are kept apart.
	worktrees := &worktree.Manager{Root: projectDir, Dir: filepath.Join(dataDir, "worktree", projectID)}
	toolbox.PathsFor = folderPaths(paths)
	// Formatters run on files the agent changes when the formatters key
	// turns them on. Detection is kept for a minute or until the key changes.
	formatList := format.Source(projectDir,
		func() *coreconfig.Formatters { return current().Formatters },
		format.Builtins(format.Probe{}), time.Minute)
	formatter := &format.Runner{Root: projectDir, List: formatList, Logger: logger}
	toolbox.Format = func() *format.Runner {
		if !current().FormattersOn() {
			return nil
		}
		return formatter
	}
	locals, err := registerLocalProviders(reg, current, creds, cat, os.Getenv)
	if err != nil {
		_ = db.Close()
		return err
	}
	router := httpapi.RouteProviders(reg)
	// One resolver picks the Default_Model and the model of every step, for
	// prompts and subagents alike; it reads config, keys and catalog live.
	models := modelpick.New(modelpick.Inputs{
		Config: current, Providers: reg, Credentials: creds, Active: locals.Active,
		Models:   func(c coreconfig.Config) []catalog.Model { return cat.Models(c.Providers) },
		Routable: modelRoutable(reg, current, cat),
	})
	subs := &agent.SubagentHost{
		Store: store, Bus: bus, Provider: router, Tools: toolbox,
		Config: current, Models: models, Hooks: hooks,
	}
	builtins.Subagents = subs
	// Codemode programs call the wrapped tools (MCP tools by default)
	// through the same Toolbox, so permissions, hooks and limits still apply.
	builtins.Codemode = &agent.Codemode{Box: toolbox}
	wtHost := &worktreeHost{}
	builtins.Worktrees = wtHost
	hosts := &coreHost{}
	builtins.Schedules, builtins.Artifacts = hosts, hosts
	// The seek tool (and the seek subagent) need the security knowledge graph.
	builtins.Seek = agentSeek(logger)
	// The findings, sbom and graph tools reach the stores and the graph engine
	// through this host; both are bound once they open below.
	secHost := newSecurityHost(projectDir, filepath.Join(dataDir, "worktree", projectID))
	builtins.Security = secHost
	builtin := tool.Builtins(builtins)
	external := func() []tool.Tool { return externalTools(mcpm.Tools(), plugins.Tools()) }
	toolbox.Source = func() []tool.Tool {
		direct, _ := agent.SplitCodemode(current(), builtin, external())
		return direct
	}
	toolbox.Wrapped = func() []tool.Tool {
		_, wrapped := agent.SplitCodemode(current(), builtin, external())
		return wrapped
	}

	// Plugin layers sit above the defaults and below every config file.
	cfgOpts.Extra = plugins.Layers
	watcher := coreconfig.NewWatcher(cfgOpts, snap, bus)
	go func() {
		for range layerReload {
			if err := watcher.Reload(); err != nil {
				logger.Printf("warning: config reload after a plugin change: %v", err)
			}
		}
	}()
	watcher.Subscribe(func(r *coreconfig.Resolved) { pm.SetGlobal(r.Config.Permissions) })
	watcher.Subscribe(mcpm.OnConfig)
	watcher.Subscribe(plugins.OnConfig)
	watcher.Subscribe(func(r *coreconfig.Resolved) {
		var u string
		if r.Config.Endpoints != nil {
			u = r.Config.Endpoints.Catalog
		}
		cat.SetURL(u)
	})
	mcpm.OnConfig(snap.Current())
	plugins.OnConfig(snap.Current())

	// The graph engine opens below; the build hook reads it when called.
	var codeEngine graph.Engine
	var fnd *findingsWiring
	links := &codeLinks{}
	codeBuild := func(ctx context.Context, root string) (codegraph.BuildReport, error) {
		if codeEngine == nil {
			return codegraph.BuildReport{}, errors.New("graph engine unavailable")
		}
		dd, _ := config.DataDir()
		rep, err := codegraph.Build(ctx, codeEngine, codegraph.BuildRequest{
			Root: root, DataDir: dd, Events: func(typ string, data json.RawMessage) { bus.Publish(typ, data) },
		})
		if err == nil {
			links.add(root)
			links.run(ctx, codeEngine, fnd.findingSource(), logger)
		}
		return rep, err
	}
	// Workspace snapshots for undo and the Changes panel: one shadow
	// repository per project work tree under the data folder.
	wtSum := sha256.Sum256([]byte(projectDir))
	snaps, serr := snapshot.Open(context.Background(), snapshot.Options{
		DataDir: filepath.Join(dataDir, "snapshot", projectID, hex.EncodeToString(wtSum[:8])),
		Root:    projectDir, Enabled: cur.SnapshotsEnabled(),
	})
	if serr != nil {
		logger.Printf("snapshots disabled: %v", serr)
		snaps = snapshot.Disabled()
	}
	go func() {
		t := time.NewTicker(snapshot.PackCheck)
		defer t.Stop()
		for range t.C {
			if err := snaps.Pack(context.Background()); err != nil {
				logger.Printf("snapshot pack: %v", err)
			}
		}
	}()
	instance := agent.NewInstanceID()
	// Artifacts keep their files under the data folder, per project.
	artifacts := &artifact.Manager{Store: store, Dir: filepath.Join(dataDir, "artifact", projectID)}
	if err := artifacts.Prune(context.Background()); err != nil {
		logger.Printf("artifact prune: %v", err)
	}
	schedules := &schedule.Runner{Store: store, Logf: logger.Printf}
	// Bellu Intel sign-in. Building it makes no network call; a bad
	// intel.url leaves the routes answering 503.
	var intelLogin httpapi.IntelLogin
	var intelB *intelBridge
	{
		url := ""
		if i := current().Intel; i != nil {
			url = i.URL
		}
		if b, ierr := newIntelBridge(creds, url); ierr != nil {
			logger.Println("warning: intel sign-in unavailable:", ierr)
		} else {
			intelB, intelLogin = b, b
		}
	}
	// Setup and vulnerability-source services; the providers count binds to
	// the core API, which does not exist yet.
	var coreAPI *httpapi.Core
	// The hosted source is <intel.url>/graph with the Intel access token.
	rd := vulnResolverDeps{Creds: creds, DB: db, Current: current, Version: version,
		HostedURL: func() string { u, _ := intelB.hostedTarget(); return u },
		HostedKey: func() string { _, k := intelB.hostedTarget(); return k }}
	if intelB != nil {
		rd.Intel = intelB
	}
	vs := newVulnSetup(db, store, creds, current, intelLogin, rd, func(ctx context.Context) (int, error) {
		return coreAPI.ProvidersConnected(ctx)
	})
	deps := httpapi.Deps{
		IntelLogin: intelLogin,
		CodeBuild:  codeBuild,
		Shells:     shells,
		Store:      store, Bus: bus, Permissions: pm, Questions: qm, Config: snap, Credentials: creds,
		Catalog: cat, Providers: reg, MCP: mcpm, OAuth: mcpOAuth,
		// Instance turns on turn claims: a turn cut off by a crash or a
		// restart is resumed by the next start.
		Runner: agent.Deps{Provider: router, Tools: toolbox, Instance: instance, Hooks: hooks,
			// Top-level sessions are named after their first prompt.
			Titles: &agent.Titler{Store: store, Provider: router, Small: models.SmallModel, Logf: logger.Printf}},
		ProjectID: projectID, ProjectDir: projectDir, Home: home,
		Reload: watcher.Reload, Skills: skills, Version: version,
		Models: models, Snapshots: snaps, Worktrees: worktrees, WorktreeBase: filepath.Join(dataDir, "worktree"),
		SnapshotsFor: folderSnapshots(dataDir, projectID, cur.SnapshotsEnabled(), logger),
		Subagents:    subs,
		ScheduleWake: schedules.Wake, Artifacts: artifacts, Plugins: plugins,
		UploadDir: filepath.Join(dataDir, "uploads"),
	}
	vs.fill(&deps)
	coreAPI = httpapi.NewCore(deps)
	shells.SetNotifier(coreAPI.Notify)
	vs.bind(coreAPI.PatchConfig)
	wtHost.core = coreAPI
	hosts.core = coreAPI
	schedules.Fire, schedules.Check = coreAPI.FireSchedule, coreAPI.CheckSchedule
	// A background subagent's result reaches its parent through the Inbox;
	// its own turns take claims like top-level ones.
	subs.Notify, subs.Instance = coreAPI.Notify, instance
	// Subagent children see the same instruction entries as their parent.
	subs.Instructions, subs.Environment = coreAPI.InstructionFiles, coreAPI.Environment
	// Turns whose process is gone (no heartbeat for 30 s) continue before
	// any route is served.
	recoverTurns(coreAPI, logger)
	// Background subagents cut off by the stop run on now, after their
	// parents, and report back when they end.
	for _, r := range subs.ResumeBackground(context.Background()) {
		switch {
		case r.Err != nil:
			logger.Printf("warning: background subagent %s: %v", r.SessionID, r.Err)
		case r.Resumed:
			logger.Printf("session %s: resumed background subagent of %s", r.SessionID, r.ParentID)
		default:
			logger.Printf("session %s: delivered background result to %s", r.SessionID, r.ParentID)
		}
	}
	coreMux := http.NewServeMux()
	// The front door authenticates every non-public route before dispatch.
	if err := coreAPI.MountCore(coreMux, nil); err != nil {
		_ = db.Close()
		return err
	}

	// Copied bellud side: graph, collectors, connectors, findings, scanners.
	tok, err := mcptoken.New()
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("mcp token: %w", err)
	}
	set, err := mcptoken.NewSet(tok)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("graph tokens: %w", err)
	}
	lensSvc := lens.NewService()
	roots := scanRoots(projectDir)
	if dd, derr := config.DataDir(); derr != nil {
		logger.Println("warning: findings unavailable:", derr)
	} else {
		fnd = openFindings(logger, os.Getenv, os.LookupEnv, dd, roots)
	}
	err = parity.seed(context.Background(), fnd)
	if err == nil {
		err = parity.finishSetup(context.Background(), creds, store)
	}
	if err != nil {
		if fnd != nil {
			fnd.stop()
			fnd.release()
		}
		_ = db.Close()
		return err
	}
	if fnd != nil {
		roots = fnd.roots.Roots()
	}
	engine, runner, intel := openGraph(logger, set, lensSvc, fnd.mcpExtras(os.Getenv), roots, fnd.collectorOptions()...)
	codeEngine = engine
	fnd.project(engine, findings.WithProjectorAfter(func(ctx context.Context) {
		links.run(ctx, engine, fnd.findingSource(), logger)
	}))
	fnd.publishScanProgress(bus)
	if fnd != nil {
		fnd.hostedClient = func() *bskg.Client { return intelB.hostedClient(0) }
	}
	// The plan is read at the start of every bellu-scan run.
	fnd.setVulnPlan(planFunc(vs.Resolver))
	fnd.applyCVEClient(vs.Resolver, vs)
	fnd.attachScanners(logger, os.Getenv, scanLookup(os.LookupEnv, cur.Scanner), engine, intel)
	secHost.bind(fnd, engine)
	if fnd != nil {
		// Every status change and rescan result reaches the Findings page live.
		fnd.run(func() { publishFindingUpdates(fnd.ctx, fnd.store, bus, findingUpdateInterval) })
	}
	if engine != nil {
		if berr := lensSvc.Bind(engine); berr != nil {
			logger.Println("warning: lenses unavailable:", berr)
		}
		if dd, derr := config.DataDir(); derr != nil {
			logger.Println("warning: graph tokens file:", derr)
		} else if werr := writeGraphTokens(dd, set); werr != nil {
			logger.Println("warning: graph tokens file:", werr)
		}
	}
	conn := openConnectors(logger, engine, set, allowedHostsOf(cfg.Hostname), fnd)
	bskgc := openBSKGCache(slog.Default(), engine, current, intelB.hostedTarget, intelB.markRevoked)
	watcher.Subscribe(func(*coreconfig.Resolved) { bskgc.refresh() })
	fnd.finishBSKGKey(logger, creds, bskgc.refresh)
	ov := openOverview(logger, os.Getenv, engine, fnd)
	pw := openPosture(logger, os.Getenv, os.LookupEnv, engine, fnd)
	rt := openRuntime(logger, os.Getenv, fnd)

	ctx, stop := parent, context.CancelFunc(func() {})
	if handleSignals {
		ctx, stop = signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	}
	defer stop()
	ctx = withParentWatch(ctx, os.Getenv) // ends with the desktop app that started this server
	bg, cancelBG := context.WithCancel(context.Background())
	// Runs even while endpoints.catalog is unset: a config reload that sets it
	// starts the refresh at once. cancelBG stops it.
	go cat.Run(bg)
	go locals.Run(bg)
	go cleanSpill(bg, spill().Cleanup, logger)
	// Schedules fire from here on; prompts of slots missed while the server
	// was down go out once, marked late.
	go schedules.Run(bg)
	watching := watcher.Start(bg) == nil

	closeAll := func() {
		shells.CloseAll()
		cancelBG()
		if watching {
			_ = watcher.Close()
		}
		mcpm.Close()
		plugins.Close()
		if rt != nil {
			rt.Close() // before the findings database closes
		}
		secHost.close()
		pw.stop()
		ov.stop()
		bskgc.stop()       // before the graph: it writes to the engine
		conn.close(logger) // before the graph: its collectors write to the engine
		fnd.stop()         // before the engine closes: the projector writes to it
		stopGraph(engine, runner, intel, logger)
		fnd.release() // after the runner stopped: its batch hook enqueues scans
		_ = db.Close()
	}

	if err := config.ValidateListen(cfg.Hostname, cfg.Password); err != nil {
		closeAll()
		return fmt.Errorf("bellu: %w", err)
	}
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		closeAll()
		return fmt.Errorf("bellu: cannot bind %s:%d: %w", cfg.Hostname, cfg.Port, err)
	}

	// The OAuth redirect points at this server's callback route:
	// BELLU_PUBLIC_URL when set (a server behind a proxy), else the URL the
	// listener is reachable at.
	mcpOAuth.Redirect = strings.TrimRight(appURL(dialHost(cfg.Hostname), listenPort(ln, cfg.Port)), "/") + "/api/mcp/auth/callback"
	if pub := strings.TrimRight(os.Getenv("BELLU_PUBLIC_URL"), "/"); pub != "" {
		mcpOAuth.Redirect = pub + "/api/mcp/auth/callback"
	}
	if intelB != nil {
		// Redirect base from the bound listener; empty unless loopback.
		var keys *bskgkey.Manager
		var modes modeSetter
		if fnd != nil {
			keys = fnd.bskgKeys
			if fnd.cve != nil {
				modes = fnd.cve
			}
		}
		intelB.bind(keys, fnd.afterSourceChange(bskgc.refresh), modes, intelRedirectBase(ln.Addr()))
	}
	var origins []string
	for _, o := range strings.Split(cfg.CORS, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	authn := newAuthenticator(cfg.Password)
	bellud := conn.wrap(scannerUnavailable(securityHandler(os.Getenv, fnd, ov, pw, rt, engine, bskgc,
		goHandler(engine, set, func() apigraph.ChildState { return apigraph.ChildReady },
			intel.option(), apigraph.WithLens(lensSvc), apigraph.WithOverlay(overlay.NewHub()))),
		fnd, config.FeatureEnabled(os.Getenv, scannersFlag, graph.IsRelease())))
	handler := &server.Server{
		Table:     table,
		Auth:      authn,
		Go:        coreFirst(coreMux, bellud),
		GoAuth:    conn.auth(graphGoAuth(table, set, authn.Authorize)),
		CORS:      origins,
		Web:       web,
		StrictAPI: true,
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	logger.Println("listening on", ln.Addr())
	// The URL goes to stdout once the listener accepts connections.
	fmt.Fprintf(stdout, "Bellu Code: %s\n", appURL(cfg.Hostname, listenPort(ln, cfg.Port)))
	if _, err := sdnotify.Ready(); err != nil {
		logger.Println("warning: sd_notify:", err)
	}

	select {
	case err := <-serveErr:
		stopTurns(coreAPI, subs, logger)
		closeAll()
		return err
	case <-ctx.Done():
	}

	logger.Println("shutting down")
	forced := false
	drain, cancel := context.WithTimeout(context.Background(), drainTimeout)
	if err := srv.Shutdown(drain); err != nil {
		forced = true
		logger.Println("drain incomplete, forcing close:", err)
		_ = srv.Close()
	}
	cancel()
	stopTurns(coreAPI, subs, logger)
	closeAll()
	if forced {
		return errors.New("forced shutdown")
	}
	return nil
}

// runMigration runs the global, project and session migrations. Each reports
// its own failure through the log; none returns an error or panics out.
func runMigration(projectDir, home string) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	defer func() {
		if r := recover(); r != nil {
			log.Error("migration failed; continuing with defaults", "error", r)
		}
	}()
	dataHome := filepath.Join(home, ".local", "share")
	o := migrate.Options{
		StateDir: filepath.Join(dataHome, "bellu"),
		Logger:   log,
		Validate: func(source string, doc []byte) error {
			_, err := coreconfig.Parse(source, doc)
			return err
		},
	}
	migrate.MigrateGlobal(filepath.Join(home, ".config"), o)
	migrate.MigrateProject(projectDir, o)
	migrate.MigrateGlobalData(context.Background(), dataHome, o)
}

// listenConfig maps the server settings of the Bellu_Config to the copied
// bellud listener config.
func listenConfig(c coreconfig.Config, webDist string) config.Config {
	out := config.Config{Hostname: config.DefaultHostname, Port: config.DefaultPort, WebDist: webDist}
	if s := c.Server; s != nil {
		if s.Hostname != "" {
			out.Hostname = s.Hostname
		}
		if s.Port != 0 {
			out.Port = s.Port
		}
		out.Password, out.CORS = s.Password, s.CORS
	}
	return out
}

// coreFirst sends a request to the core mux when it has a route for it and to
// the copied bellud handler otherwise.
func coreFirst(core *http.ServeMux, rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := core.Handler(r); pattern != "" {
			core.ServeHTTP(w, r)
			return
		}
		rest.ServeHTTP(w, r)
	})
}

// routeFallback returns the registry fallback that serves catalog providers
// by SDK package and Custom_Providers by endpoint. Lookup and Models read the
// live catalog merged with the live config on every call. A nil cat gives no
// fallback.
func routeFallback(current func() coreconfig.Config, cat *catalog.Catalog, key func(id string) func() string) provider.Fallback {
	if cat == nil {
		return nil
	}
	return route.Factory(route.Config{
		Models: func(id string) []catalog.Model {
			var out []catalog.Model
			for _, m := range cat.Models(current().Providers) {
				if m.ProviderID == id {
					out = append(out, m)
				}
			}
			return out
		},
		Lookup: func(pid, mid string) (catalog.Model, bool) {
			for _, m := range cat.Models(current().Providers) {
				if m.ProviderID == pid && m.ID == mid {
					return m, true
				}
			}
			return catalog.Model{}, false
		},
		Key:     key,
		Options: func(id string) coreconfig.Provider { return current().Providers[id] },
	})
}

// modelRoutable returns the Routable input of modelpick: a model of a
// registered (dedicated) provider is routable; a model of a fallback
// provider is routable when route can serve it.
func modelRoutable(reg *provider.Registry, current func() coreconfig.Config, cat *catalog.Catalog) func(pid, mid string) bool {
	return func(pid, mid string) bool {
		for _, id := range reg.IDs() {
			if id == pid {
				return true
			}
		}
		p, ok := reg.Get(pid)
		if !ok {
			return false
		}
		rp, ok := p.(*route.Provider)
		if !ok {
			return true
		}
		for _, m := range cat.Models(current().Providers) {
			if m.ProviderID == pid && m.ID == mid {
				return rp.Serves(m)
			}
		}
		return false
	}
}

// newProviders registers every native provider plus the hosted ones, and
// installs the route fallback for catalog providers and Custom_Providers.
func newProviders(current func() coreconfig.Config, creds *credential.Store, cat *catalog.Catalog) (*provider.Registry, error) {
	cfg := current()
	reg := provider.NewRegistry()
	if err := providerall.Register(reg, providerall.Options{Store: creds, Endpoint: func(id string) string { return current().Providers[id].Endpoint }}); err != nil {
		return nil, err
	}
	key := func(id string) func() string {
		return func() string {
			c, ok, err := creds.Get(id)
			if err != nil || !ok {
				return ""
			}
			if c.Key != "" {
				return c.Key.Reveal()
			}
			return c.Access.Reveal()
		}
	}
	orCfg := openrouter.Config{APIKey: key(openrouter.ID),
		BaseURLFunc: func() string { return current().Providers[openrouter.ID].Endpoint }}
	if p, ok := cfg.Providers[openrouter.ID]; ok {
		orCfg.BaseURL = p.Endpoint
	}
	if err := reg.Register(openrouter.New(orCfg)); err != nil {
		return nil, err
	}
	if err := registerKeyProviders(reg, current, key); err != nil {
		return nil, err
	}
	reg.SetFallback(routeFallback(current, cat, key))
	if cfg.Endpoints != nil {
		if p, ok := providerbellu.New(providerbellu.Config{Inference: cfg.Endpoints.Inference, APIKey: key(providerbellu.ID)}); ok {
			if err := reg.Register(p); err != nil {
				return nil, err
			}
		}
	}
	return reg, nil
}

// openAuth lets every request through. serve uses it only without a password,
// which ValidateListen allows only on loopback (Requirement 12.5).
type openAuth struct{ auth.Authenticator }

func (openAuth) Authorize(*http.Request) bool { return true }

// newAuthenticator returns the copied password authenticator, or an open one
// when no password is set.
func newAuthenticator(password string) auth.Authenticator {
	a := auth.New(password)
	if password == "" {
		return openAuth{a}
	}
	return a
}

// recoverTurns resumes the turns a stopped or crashed process left claimed.
// A failure is logged and never stops the start.
func recoverTurns(core *httpapi.Core, logger *log.Logger) {
	res, err := core.Recover(context.Background())
	if err != nil {
		logger.Println("warning: crash recovery:", err)
		return
	}
	for _, r := range res {
		switch {
		case r.Err != nil:
			logger.Printf("warning: resume session %s: %v", r.SessionID, r.Err)
		case r.Failed:
			logger.Printf("session %s: turn interrupted too often, not resumed", r.SessionID)
		default:
			logger.Printf("session %s: resumed turn %s after a restart", r.SessionID, r.TurnID)
		}
	}
}

// cleanSpill removes old saved tool outputs now and then every hour until
// ctx ends. A failure is logged and the next round tries again.
func cleanSpill(ctx context.Context, clean func(time.Time) error, logger *log.Logger) {
	run := func() {
		if err := clean(time.Now()); err != nil {
			logger.Println("warning: tool output cleanup:", err)
		}
	}
	run()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// stopTurns aborts the running turns on a graceful shutdown and keeps their
// claims, so the next start resumes them.
func stopTurns(core *httpapi.Core, subs *agent.SubagentHost, logger *log.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*agent.AbortGrace)
	defer cancel()
	if err := core.Shutdown(ctx); err != nil {
		logger.Println("warning: turns still running at shutdown:", err)
	}
	// Background subagents keep their claims and owed results too.
	if err := subs.Shutdown(ctx); err != nil {
		logger.Println("warning: background subagents still running at shutdown:", err)
	}
}

// registerHooks registers the compiled-in hook handlers. Every handler of
// the runtime is added here with hooks.Register(point, handler); there is no
// config key and no command hook. The runtime ships no handlers yet.
func registerHooks(hooks *hook.Runner) { _ = hooks }
