// Command bellu is the Bellu Code server and CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	apigraph "github.com/dhana0123/bellu-code/internal/api/graph"
	"github.com/dhana0123/bellu-code/internal/collectors"
	"github.com/dhana0123/bellu-code/internal/collectors/codesec"
	"github.com/dhana0123/bellu-code/internal/collectors/docker"
	"github.com/dhana0123/bellu-code/internal/collectors/host"
	"github.com/dhana0123/bellu-code/internal/collectors/iac"
	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/correlate"
	"github.com/dhana0123/bellu-code/internal/cveupdate"
	"github.com/dhana0123/bellu-code/internal/graph"
	intelbundle "github.com/dhana0123/bellu-code/internal/intel/bundle"
	intelstore "github.com/dhana0123/bellu-code/internal/intel/store"
	intelsync "github.com/dhana0123/bellu-code/internal/intel/sync"
	"github.com/dhana0123/bellu-code/internal/lens"
	"github.com/dhana0123/bellu-code/internal/lens/lensmcp"
	"github.com/dhana0123/bellu-code/internal/mcptoken"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/seek"
)

const (
	drainTimeout     = 30 * time.Second
	childStopTimeout = 10 * time.Second
)

func main() {
	cleanupOldBinary()
	os.Exit(runCLI(os.Args[1:], processEnv()))
}

// mcpExtras composes the extra bellu-graph MCP tools: the lens tools always,
// and seek_retrieve only when both seek settings are valid. Warnings and errors
// name the variable, never its value.
func mcpExtras(logger *log.Logger, lens func(*mcp.Server)) func(*mcp.Server) {
	ret := seekRetriever(logger)
	if ret == nil {
		return lens
	}
	seekExtras := seek.Extras(ret)
	return func(s *mcp.Server) {
		lens(s)
		seekExtras(s)
	}
}

// composeExtras runs lens then the optional security tools registrar.
func composeExtras(lens, security func(*mcp.Server)) func(*mcp.Server) {
	if security == nil {
		return lens
	}
	return func(s *mcp.Server) {
		lens(s)
		security(s)
	}
}

// openGraph opens the graph engine and, when it is enabled and ready, starts the
// collector runner. A failed open leaves the engine disabled; serving continues.
func openGraph(logger *log.Logger, set mcptoken.Set, lensSvc *lens.Service, security func(*mcp.Server), roots []string, runnerOpts ...collectors.Option) (graph.Engine, *collectors.Runner, *intelStack) {
	gcfg, err := graph.LoadConfig()
	if err != nil {
		logger.Println("warning: graph config:", err)
		return nil, nil, nil
	}
	gcfg.MCPToken = set.Write.String()
	gcfg.Grants = grantsOf(set)
	gcfg.MCPExtras = mcpExtras(logger, composeExtras(lensmcp.Extras(lensSvc), security))
	eng, err := graph.Open(context.Background(), gcfg)
	if err != nil {
		logger.Println("warning: graph unavailable:", err)
		return nil, nil, nil
	}
	if graph.StateOf(eng).Kind != graph.StateReady {
		return eng, nil, nil
	}
	cols := []collectors.Collector{
		host.New(15 * time.Second),
		docker.New(docker.WithInterval(30 * time.Second)),
	}
	if len(roots) > 0 {
		// Secrets are scanned by the bellu-scan secret Kind; the gitleaks-based
		// secrets collector was retired with secretscan (task 21.34).
		cols = append(cols, codesec.New(roots...), iac.New(roots...))
	}
	// The Syncer is created before the Correlator, so its callback reaches the
	// Correlator through a pointer set once the Correlator exists.
	var cor atomic.Pointer[correlate.Correlator]
	in := openIntel(logger, gcfg.Dir, func() {
		if c := cor.Load(); c != nil {
			c.Wake()
		}
	})
	if in != nil {
		in.cor = correlate.New(eng, in.store)
		cor.Store(in.cor)
		cols = append(cols, in.cor)
	}
	r := collectors.New(eng, cols, append([]collectors.Option{collectors.WithLogger(logger)}, runnerOpts...)...)
	r.Start(context.Background())
	if in != nil {
		in.cor.Start(context.Background(), r)
	}
	return eng, r, in
}

// intelStack is the intel store and the Syncer that keeps it current.
type intelStack struct {
	store  *intelstore.Store
	syncer *intelsync.Syncer
	cor    *correlate.Correlator
	cancel context.CancelFunc
	done   chan struct{}
}

// option returns the API option serving the intel status; nil-safe.
func (i *intelStack) option() apigraph.Option {
	if i == nil {
		return apigraph.WithIntel(nil)
	}
	return apigraph.WithIntel(i.syncer.Status)
}

// stopSyncer cancels the Syncer and waits for it to return.
func (i *intelStack) stopSyncer() {
	if i == nil {
		return
	}
	i.cancel()
	<-i.done
	i.cor.Stop()
}

// intelDir returns BELLU_INTEL_DIR, else an "intel" directory beside the graph directory.
func intelDir(graphDir string) string {
	if v := strings.TrimSpace(os.Getenv("BELLU_INTEL_DIR")); v != "" {
		return v
	}
	return filepath.Join(filepath.Dir(graphDir), "intel")
}

// openIntel opens the intel store and starts the Syncer. A failure leaves
// intel disabled; serving continues.
func openIntel(logger *log.Logger, graphDir string, onImported func()) *intelStack {
	st, err := intelstore.Open(intelDir(graphDir))
	if err != nil {
		logger.Println("warning: intel unavailable:", err)
		return nil
	}
	cfg := intelsync.Config{URL: strings.TrimSpace(os.Getenv("BELLU_INTEL_URL"))}
	if key, kerr := intelbundle.LoadPinnedKey(); kerr != nil {
		logger.Println("warning: intel sync disabled:", kerr)
	} else {
		cfg.Key = key
	}
	sy := intelsync.New(cfg, st, onImported)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		sy.Run(ctx)
	}()
	return &intelStack{store: st, syncer: sy, cancel: cancel, done: done}
}

// stopGraph stops the syncer, the runner, then closes the engine and the intel store.
func stopGraph(eng graph.Engine, r *collectors.Runner, in *intelStack, logger *log.Logger) {
	in.stopSyncer()
	if r != nil {
		r.Stop()
	}
	defer func() {
		if in != nil {
			if err := in.store.Close(); err != nil {
				logger.Println("intel close:", err)
			}
		}
	}()
	if eng == nil {
		return
	}
	c, cancel := context.WithTimeout(context.Background(), childStopTimeout)
	defer cancel()
	if err := eng.Close(c); err != nil {
		logger.Println("graph close:", err)
	}
}

// goHandler serves the Go-owned routes: the MCP endpoint and the graph read API.
func goHandler(eng graph.Engine, set mcptoken.Set, child func() apigraph.ChildState, opts ...apigraph.Option) http.Handler {
	var mcp http.Handler
	if eng == nil {
		mcp = graph.UnavailableHandler("graph disabled")
	} else {
		mcp = eng.MCPHandler()
	}
	api := apigraph.New(eng, child, opts...)
	mux := http.NewServeMux()
	hs := graph.HandlersOf(eng)
	mux.Handle(apigraph.Prefix+"/mcp", mcp)
	mux.Handle(apigraph.Prefix+"/graphql", hs.GraphQL)
	mux.Handle(apigraph.Prefix+"/subscribe", hs.Subscribe)
	mux.Handle(apigraph.Prefix+"/debug", hs.Debug)
	mux.Handle(apigraph.Prefix+"/debug/", hs.Debug)
	mux.Handle(apigraph.Prefix+"/metrics", hs.Metrics)
	mux.Handle("/", api) // reads and POST /batches
	return roleMiddleware(set, mux)
}

// scanRoots returns the code scan roots from BELLU_SCAN_ROOTS (colon
// separated), defaulting to the repository root. A root that is the home
// directory or a folder above it (the server started from ~) is left out:
// scanning it covers every project and cache at once.
func scanRoots(repo string) []string {
	var out []string
	for _, r := range strings.Split(os.Getenv("BELLU_SCAN_ROOTS"), ":") {
		if r = strings.TrimSpace(r); r != "" && !tooBroadRoot(r) {
			out = append(out, r)
		}
	}
	if len(out) == 0 && repo != "" && !tooBroadRoot(repo) {
		out = []string{repo}
	}
	return out
}

// tooBroadRoot reports a root that must not be scanned, logging why once.
func tooBroadRoot(r string) bool {
	abs, err := filepath.Abs(r)
	if err != nil || !belluscan.TooBroad(abs) {
		return false
	}
	log.Printf("warning: not scanning %s: it is the home directory or contains it; start the server in a project folder or set BELLU_SCAN_ROOTS", abs)
	return true
}

// childLaunch returns the child command and working directory. A non-empty
// cliBin selects the compiled bellucode-cli binary and skips bun and
// packages/cli resolution; otherwise the bun-based command runs from packages/cli.
func childLaunch(cliBin, repo string) (command []string, dir string, err error) {
	if cliBin = strings.TrimSpace(cliBin); cliBin != "" {
		return []string{cliBin, "serve", "--stdio", "--hostname", "127.0.0.1", "--port", "0"}, "", nil
	}
	dir, err = findCLIDir(repo)
	if err != nil {
		return nil, "", err
	}
	bun, err := findBun()
	if err != nil {
		return nil, "", err
	}
	return []string{bun, "run", "src/index.ts", "serve", "--stdio", "--hostname", "127.0.0.1", "--port", "0"}, dir, nil
}

// findCLIDir resolves <repo>/packages/cli from the flag/env or by walking up from the executable and cwd.
func findCLIDir(repo string) (string, error) {
	if repo != "" {
		d := filepath.Join(repo, "packages", "cli")
		if isDir(d) {
			return d, nil
		}
		return "", fmt.Errorf("repo %q has no packages/cli", repo)
	}
	var starts []string
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	for _, s := range starts {
		for d := s; ; d = filepath.Dir(d) {
			if c := filepath.Join(d, "packages", "cli"); isDir(c) {
				return c, nil
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return "", errors.New("cannot find packages/cli; set --repo or BELLU_REPO")
}

func findBun() (string, error) {
	if p, err := exec.LookPath("bun"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".bun", "bin", "bun")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("bun not found in PATH or ~/.bun/bin")
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// runCVE runs `bellud cve update|status|import`.
func runCVE(args []string) error {
	cfg, err := config.LoadCVEEnv()
	if err != nil {
		return err
	}
	dir, err := config.DataDir()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cveupdate.RunCLI(ctx, args, cveupdate.CLIEnv{
		DataDir: dir, Config: cfg, Version: "dev", Stdout: os.Stdout, Stderr: os.Stderr,
	})
}
