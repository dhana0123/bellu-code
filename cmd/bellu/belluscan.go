package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	apiscans "github.com/dhana0123/bellu-code/internal/api/scans"
	"github.com/dhana0123/bellu-code/internal/config"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/scanners/sandbox"
	"github.com/dhana0123/bellu-code/internal/scanners/sbomstore"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// belluScanSettingKey is the setting that points at the bellu-scan executable.
const belluScanSettingKey = "scanner.bellu_scan_path"

// binaryStatus reports whether the bellu-scan executable resolved and, when it
// did not, where it was looked for.
type binaryStatus struct {
	Available bool
	Searched  []string
	Setting   string
}

// belluScanSearched lists the executables resolveBelluScan tries, in order: the
// configured path alone, else a bellu-scan next to exe, then
// <dataDir>/bin/bellu-scan. The copy bundled into the build is not a path and
// is not listed.
func belluScanSearched(configured, exe, dataDir string) []string {
	if configured != "" {
		return []string{configured}
	}
	var cands []string
	if exe != "" {
		cands = append(cands, filepath.Join(filepath.Dir(exe), sandbox.ExeName("bellu-scan")))
	}
	return append(cands, filepath.Join(dataDir, "bin", sandbox.ExeName("bellu-scan")))
}

// resolveBelluScan resolves the bellu-scan executable: the configured path
// (scanner.bellu_scan_path), else a bellu-scan next to exe (the server
// executable), else <dataDir>/bin/bellu-scan, else the copy bundled into the
// build. A configured path that is not an executable file makes the scanner
// unavailable; it never falls through, so a typo is not hidden.
func resolveBelluScan(configured, exe, dataDir string) (string, error) {
	if configured != "" {
		return sandbox.Resolve(configured, "", dataDir)
	}
	for _, cand := range belluScanSearched(configured, exe, dataDir) {
		if sandbox.IsExecutable(cand) {
			return cand, nil
		}
	}
	return sandbox.Resolve("", "", dataDir)
}

// belluScanBinary resolves the bellu-scan executable on each run (see
// resolveBelluScan). Any failure only makes the scanner unavailable.
func belluScanBinary(configured, dataDir string) func() (string, error) {
	return func() (string, error) {
		exe, _ := os.Executable()
		return resolveBelluScan(configured, exe, dataDir)
	}
}

// progressPublishers maps a findings wiring to the function that puts a
// bellu-scan progress line on the core event bus as scan.progress.
var progressPublishers sync.Map // *findingsWiring -> func(root, line string)

// publishScanProgress makes w publish every bellu-scan progress line as a
// scan.progress {root, line} event on bus. Call before attachScanners.
func (w *findingsWiring) publishScanProgress(bus *event.Bus) {
	if w == nil || bus == nil {
		return
	}
	progressPublishers.Store(w, func(root, line string) {
		_, _ = bus.PublishJSON(event.TypeScanProgress, struct {
			Root string `json:"root"`
			Line string `json:"line"`
		}{root, line})
	})
}

// scanLookup overlays the Bellu_Config scanner settings (scanner.bellu_scan_path
// and scanner.job_timeout) on the environment lookup the copied scanner config
// reads, so the core config wins over the scanners.* keys.
func scanLookup(lookup func(string) (string, bool), sc *coreconfig.Scanner) func(string) (string, bool) {
	if sc == nil {
		return lookup
	}
	return func(name string) (string, bool) {
		switch {
		case name == "BELLU_SCANNERS_BELLUSCAN_PATH" && sc.BelluScanPath != "":
			return sc.BelluScanPath, true
		case name == "BELLU_SCANNERS_JOB_TIMEOUT" && sc.JobTimeout != "":
			return sc.JobTimeout, true
		}
		return lookup(name)
	}
}

// scannerUnavailable answers POST /api/experimental/scans/projects with 503
// scanner_unavailable when the scanner is switched on but did not start (no
// executable resolved or its configuration failed to load). Every other route
// passes through, so the rest of the server keeps working (Req 13.6).
func scannerUnavailable(next http.Handler, w *findingsWiring, enabled bool) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if enabled && r.Method == http.MethodPost && r.URL.Path == "/api/experimental/scans/projects" &&
			(w == nil || w.projects == nil) {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(rw).Encode(map[string]string{
				"_tag": "ServiceUnavailableError", "message": "bellu-scan is unavailable",
				"service": "bellu-scan", "code": "scanner_unavailable",
			})
			return
		}
		next.ServeHTTP(rw, r)
	})
}

// attachBelluScan appends the bellu-scan adapters and starts the project scan
// service behind POST /api/experimental/scans/projects. Every Kind is on when a
// bellu-scan binary resolves, except those set to false in
// scanners.belluscan.<kind>. Git roots get a git history secrets scan. When no
// executable resolves, one warning names the searched paths and
// scanner.bellu_scan_path, nothing starts, binaryStatus reports unavailable and
// project scans answer 503 scanner_unavailable (scannerUnavailable). When the
// configuration or a component fails to load, a warning is logged and the
// status reports unavailable. Call once, from attachScanners.
func (w *findingsWiring) attachBelluScan(logger interface{ Println(...any) }, lookup func(string) (string, bool)) {
	exe, _ := os.Executable()
	bc, err := config.LoadBelluScan(lookup)
	if err != nil {
		w.setBinary(false, belluScanSearched("", exe, w.dataDir))
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	searched := belluScanSearched(bc.Path, exe, w.dataDir)
	_, binErr := belluScanBinary(bc.Path, w.dataDir)()
	w.setBinary(binErr == nil, searched)
	if binErr != nil {
		logger.Println("warning: bellu-scan not found: searched", strings.Join(searched, ", ")+"; set "+belluScanSettingKey+" to its path:", binErr)
	}
	var kinds []scanners.Kind
	for _, k := range bc.Kinds(binErr == nil) {
		kinds = append(kinds, scanners.Kind(k))
	}
	if len(kinds) == 0 {
		return
	}
	settings, err := config.LoadScanners(lookup)
	if err != nil {
		w.setBinary(false, searched)
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	// The Coordinator is built before Projects, so progress goes through a
	// pointer set once Projects exists.
	var projects atomic.Pointer[belluscan.Projects]
	opts := belluscan.Options{
		OnProgress: func(root string, line belluscan.ProgressLine) {
			if pr := projects.Load(); pr != nil {
				line = pr.OnProgress(root, line)
			}
			if pub, ok := progressPublishers.Load(w); ok {
				if raw, err := json.Marshal(line); err == nil {
					pub.(func(string, string))(root, string(raw))
				}
			}
		},
		Binary: belluScanBinary(bc.Path, w.dataDir),
		RunDir: filepath.Join(w.dataDir, "run"),
		Kinds:  kinds,
		Logger: slog.Default(),
		// The retired secretscan adapter scanned git history by default.
		GitHistory: true,
		// One bellu-scan run covers every engine of a project, so it gets the
		// job limit (scanners.job_timeout, default 1 h), not a fixed 10 minutes.
		Timeout:  settings.JobTimeout,
		VulnPlan: w.currentVulnPlan,
	}
	if cc, cerr := config.LoadCVE(lookup); cerr == nil {
		opts.BSKGURL = cc.BSKGURL
		opts.BSKGKey = func() string {
			if w.bskgKeys != nil {
				return w.bskgKeys.Key()
			}
			return cc.BSKGKey.Reveal()
		}
	}
	co, err := belluscan.New(opts)
	if err != nil {
		w.setBinary(false, searched)
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	as, err := belluscan.NewAdapters(co, belluscan.AdapterOptions{SBOMStore: sbomstore.New(w.db), Gaps: vulnsource.NewCache(w.db.DB())})
	if err != nil {
		_ = co.Close()
		w.setBinary(false, searched)
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	// A removed root loses its scan cache; its stored findings stay (Req 34.8).
	w.roots.Subscribe(func(ev belluscan.Event) {
		if ev.Kind == belluscan.EventRemoved {
			if err := co.Forget(ev.Root.Path); err != nil {
				logger.Println("warning: remove bellu-scan cache:", err)
			}
		}
	})
	pr, err := belluscan.NewProjects(w.ctx, belluscan.ProjectsOptions{
		Roots: w.roots, Coord: co, Jobs: w.mgr, Concurrency: settings.ProjectConcurrency,
	})
	if err != nil {
		_ = co.Close()
		w.setBinary(false, searched)
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	projects.Store(pr)
	w.mu.Lock()
	w.coord, w.projects = co, pr
	w.adapters = append(w.adapters, as...)
	w.mu.Unlock()
	w.mgr.Register(as...)
}

// setBinary records the bellu-scan binary status.
func (w *findingsWiring) setBinary(available bool, searched []string) {
	w.mu.Lock()
	w.belluBinary = binaryStatus{Available: available, Searched: append([]string(nil), searched...), Setting: belluScanSettingKey}
	w.mu.Unlock()
}

// binaryStatus returns the bellu-scan binary status. Before attachBelluScan
// runs (or when security_scanners is off) it reports unavailable with no
// searched paths.
func (w *findingsWiring) binaryStatus() binaryStatus {
	if w == nil {
		return binaryStatus{Setting: belluScanSettingKey}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.belluBinary
	st.Searched = append([]string(nil), st.Searched...)
	if st.Setting == "" {
		st.Setting = belluScanSettingKey
	}
	return st
}

// projectSubmitter returns the project scan service for the API, or nil (as a
// nil interface) when bellu-scan is not enabled.
func (w *findingsWiring) projectSubmitter() apiscans.ProjectSubmitter {
	if w == nil || w.projects == nil {
		return nil
	}
	return w.projects
}

// rootService returns the scan root store for the API, or nil (as a nil
// interface) when there is none.
func (w *findingsWiring) rootService() apiscans.RootService {
	if w == nil || w.roots == nil {
		return nil
	}
	return w.roots
}

// progressService returns the scan progress store for the event stream, or nil
// (as a nil interface) when there is none.
func (w *findingsWiring) progressService() apiscans.ProgressService {
	if w == nil || w.roots == nil {
		return nil
	}
	return w.roots
}
