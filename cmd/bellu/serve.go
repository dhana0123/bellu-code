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
	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/catalog"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	"github.com/dhana0123/bellu-code/internal/core/migrate"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	providerall "github.com/dhana0123/bellu-code/internal/core/provider/all"
	providerbellu "github.com/dhana0123/bellu-code/internal/core/provider/bellu"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/tool"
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
	sum := sha256.Sum256([]byte(projectDir))
	projectID := "prj_" + hex.EncodeToString(sum[:8])
	if _, err := db.ExecContext(context.Background(),
		`INSERT OR IGNORE INTO project (id, root, name, time_created) VALUES (?, ?, ?, ?)`,
		projectID, projectDir, filepath.Base(projectDir), time.Now().UnixMilli()); err != nil {
		_ = db.Close()
		return fmt.Errorf("create project: %w", err)
	}
	if err := db.QueryRowContext(context.Background(), `SELECT id FROM project WHERE root = ?`, projectDir).Scan(&projectID); err != nil {
		_ = db.Close()
		return fmt.Errorf("read project: %w", err)
	}
	bus := event.New()
	store := session.NewStore(db, bus)
	creds := credential.Open(dataDir)
	cur := snap.Current().Config
	var catURL string
	if cur.Endpoints != nil {
		catURL = cur.Endpoints.Catalog
	}
	cat, err := catalog.New(catalog.Options{URL: catURL, Logger: log.New(os.Stderr, "", log.LstdFlags)})
	if err != nil {
		_ = db.Close()
		return err
	}
	reg, err := newProviders(cur, creds)
	if err == nil {
		err = parity.registerProvider(reg)
	}
	if err != nil {
		_ = db.Close()
		return err
	}
	pm := permission.New(bus, cur.Permissions)
	mcpm := mcp.New(mcp.Options{Publisher: bus, Dir: projectDir})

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
		return skill.Discover(skill.Folders(home, projectDir, current().Skills))
	}
	builtins := tool.Builtin{Paths: paths, Skills: skillSource{skills}}
	toolbox := &agent.Toolbox{Permissions: pm}
	router := httpapi.RouteProviders(reg)
	subs := &agent.SubagentHost{
		Store: store, Bus: bus, Provider: router, Tools: toolbox,
		Config: current, Model: cur.Model,
	}
	builtins.Subagents = subs
	builtin := tool.Builtins(builtins)
	toolbox.Source = func() []tool.Tool { return append(append([]tool.Tool{}, builtin...), mcpm.Tools()...) }

	watcher := coreconfig.NewWatcher(cfgOpts, snap, bus)
	watcher.Subscribe(func(r *coreconfig.Resolved) { pm.SetGlobal(r.Config.Permissions) })
	watcher.Subscribe(mcpm.OnConfig)
	watcher.Subscribe(func(r *coreconfig.Resolved) {
		if r.Config.Endpoints != nil {
			cat.SetURL(r.Config.Endpoints.Catalog)
		}
	})
	mcpm.OnConfig(snap.Current())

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
	coreAPI := httpapi.NewCore(httpapi.Deps{
		CodeBuild: codeBuild,
		Store:     store, Bus: bus, Permissions: pm, Config: snap, Credentials: creds,
		Catalog: cat, Providers: reg, MCP: mcpm,
		Runner:    agent.Deps{Provider: router, Tools: toolbox},
		ProjectID: projectID, ProjectDir: projectDir, Home: home,
		Reload: watcher.Reload, Skills: skills, Version: version,
	})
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
	if err := parity.seed(context.Background(), fnd); err != nil {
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
	fnd.attachScanners(logger, os.Getenv, scanLookup(os.LookupEnv, cur.Scanner), engine, intel)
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
	var bskgc *bskgWiring
	if fnd != nil && fnd.bskgKeys != nil {
		bskgc = openBSKGCache(slog.Default(), engine, current, fnd.bskgKeys.Key)
	} else {
		bskgc = openBSKGCache(slog.Default(), engine, current, nil)
	}
	watcher.Subscribe(func(*coreconfig.Resolved) { bskgc.refresh() })
	fnd.finishBSKGKey(logger, creds, bskgc.refresh)
	ov := openOverview(logger, os.Getenv, engine, fnd)
	pw := openPosture(logger, os.Getenv, os.LookupEnv, engine, fnd)
	rt := openRuntime(logger, os.Getenv, fnd)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bg, cancelBG := context.WithCancel(context.Background())
	if catURL != "" {
		go cat.Run(bg)
	}
	watching := watcher.Start(bg) == nil

	closeAll := func() {
		cancelBG()
		if watching {
			_ = watcher.Close()
		}
		mcpm.Close()
		if rt != nil {
			rt.Close() // before the findings database closes
		}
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

// newProviders registers every native provider plus the hosted ones.
func newProviders(cfg coreconfig.Config, creds *credential.Store) (*provider.Registry, error) {
	reg := provider.NewRegistry()
	if err := providerall.Register(reg, providerall.Options{Store: creds}); err != nil {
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
	orCfg := openrouter.Config{APIKey: key(openrouter.ID)}
	if p, ok := cfg.Providers[openrouter.ID]; ok {
		orCfg.BaseURL = p.Endpoint
	}
	if err := reg.Register(openrouter.New(orCfg)); err != nil {
		return nil, err
	}
	if cfg.Endpoints != nil {
		if p, ok := providerbellu.New(providerbellu.Config{Inference: cfg.Endpoints.Inference, APIKey: key(providerbellu.ID)}); ok {
			if err := reg.Register(p); err != nil {
				return nil, err
			}
		}
	}
	return reg, nil
}

// skillSource looks skills up by name for the skill tool.
type skillSource struct{ list func() skill.Result }

func (s skillSource) Skill(name string) (tool.SkillBody, bool) {
	for _, k := range s.list().Skills {
		if k.Name == name {
			return tool.SkillBody{Name: k.Name, Directory: filepath.Dir(k.Path), Body: k.Content}, true
		}
	}
	return tool.SkillBody{}, false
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
