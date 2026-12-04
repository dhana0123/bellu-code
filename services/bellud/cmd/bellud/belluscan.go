package main

import (
	"log/slog"
	"os"
	"path/filepath"

	apiscans "github.com/bellu/bellucode/services/bellud/internal/api/scans"
	"github.com/bellu/bellucode/services/bellud/internal/config"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/sandbox"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/sbomstore"
)

// belluScanBinary resolves the bellu-scan executable on each run: the
// configured path, else a bellu-scan next to the bellud executable (Req 42.6),
// else the bundled copy. Any failure only makes the scanner unavailable.
func belluScanBinary(configured, dataDir string) func() (string, error) {
	return func() (string, error) {
		if configured == "" {
			if exe, err := os.Executable(); err == nil {
				cand := filepath.Join(filepath.Dir(exe), "bellu-scan")
				if fi, err := os.Stat(cand); err == nil && fi.Mode().IsRegular() {
					return sandbox.Resolve(cand, "", dataDir)
				}
			}
		}
		return sandbox.Resolve(configured, "", dataDir)
	}
}

// attachBelluScan registers the bellu-scan adapters and starts the project
// scan service behind POST /api/experimental/scans/projects. The retired Kinds
// (config.BelluScanRetiredKinds) are on by default when a bellu-scan binary
// resolves (Req 38.3); the others register only when scanners.belluscan.<kind>
// is true (Req 38.1) and replace their Legacy_Adapter. Git roots get a git
// history secrets scan, as the retired secretscan adapter did. With no Kind on, nothing starts
// and the route answers 409 scanner_unavailable. Safe to call once, after the
// legacy adapters are registered.
func (w *findingsWiring) attachBelluScan(logger interface{ Println(...any) }, lookup func(string) (string, bool)) {
	bc, err := config.LoadBelluScan(lookup)
	if err != nil {
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	_, binErr := belluScanBinary(bc.Path, w.dataDir)()
	var kinds []scanners.Kind
	for _, k := range bc.Kinds(binErr == nil) {
		kinds = append(kinds, scanners.Kind(k))
	}
	if len(kinds) == 0 {
		return
	}
	settings, err := config.LoadScanners(lookup)
	if err != nil {
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	opts := belluscan.Options{
		Binary: belluScanBinary(bc.Path, w.dataDir),
		RunDir: filepath.Join(w.dataDir, "run"),
		Kinds:  kinds,
		Logger: slog.Default(),
		// The retired secretscan adapter scanned git history by default.
		GitHistory: true,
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
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	as, err := belluscan.NewAdapters(co, belluscan.AdapterOptions{SBOMStore: sbomstore.New(w.db)})
	if err != nil {
		_ = co.Close()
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
		logger.Println("warning: bellu-scan unavailable:", err)
		return
	}
	w.mu.Lock()
	w.coord, w.projects = co, pr
	for _, a := range as {
		w.adapters = replaceKind(w.adapters, a)
	}
	w.mu.Unlock()
	w.mgr.Register(as...)
}

// replaceKind swaps the adapter of a's Kind, or appends a.
func replaceKind(list []scanners.Adapter, a scanners.Adapter) []scanners.Adapter {
	for i, x := range list {
		if x.Kind() == a.Kind() {
			list[i] = a
			return list
		}
	}
	return append(list, a)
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
