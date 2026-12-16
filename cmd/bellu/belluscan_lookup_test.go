package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/scanners/sandbox"
)

func writeExe(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// Every combination of configured path, sibling binary and bundled copy
// resolves in the order configured path, sibling, <data>/bin, bundled
// (Requirement 13.3).
func TestResolveBelluScanLookupOrder(t *testing.T) {
	_, _, bundled := sandbox.Embedded()
	for _, hasCfg := range []bool{false, true} {
		for _, hasSib := range []bool{false, true} {
			for _, hasData := range []bool{false, true} {
				root := t.TempDir()
				dataDir := filepath.Join(root, "data")
				exe := filepath.Join(root, "srv", "bellu")
				cfg, sib, data := filepath.Join(root, "cfg", "scan"), filepath.Join(root, "srv", "bellu-scan"), filepath.Join(dataDir, "bin", "bellu-scan")
				configured := ""
				if hasCfg {
					writeExe(t, cfg, 0o755)
					configured = cfg
				}
				if hasSib {
					writeExe(t, sib, 0o755)
				}
				if hasData {
					writeExe(t, data, 0o755)
				}
				got, err := resolveBelluScan(configured, exe, dataDir)
				switch {
				case hasCfg:
					if err != nil || got != cfg {
						t.Fatalf("cfg=%v sib=%v data=%v: got %q %v, want configured", hasCfg, hasSib, hasData, got, err)
					}
				case hasSib:
					if err != nil || got != sib {
						t.Fatalf("cfg=%v sib=%v data=%v: got %q %v, want sibling", hasCfg, hasSib, hasData, got, err)
					}
				case hasData:
					if err != nil || got != data {
						t.Fatalf("cfg=%v sib=%v data=%v: got %q %v, want data bin", hasCfg, hasSib, hasData, got, err)
					}
				case bundled:
					if err != nil || !strings.HasPrefix(got, dataDir) {
						t.Fatalf("want bundled copy under data dir, got %q %v", got, err)
					}
				default:
					if err == nil {
						t.Fatalf("nothing available must be an error, got %q", got)
					}
				}
			}
		}
	}
}

// A configured path that is missing or not executable never falls through to
// the sibling or bundled copy (Requirement 13.3, 13.6).
func TestResolveBelluScanBadConfiguredPathDoesNotFallThrough(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "bellu")
	writeExe(t, filepath.Join(root, "bellu-scan"), 0o755)
	if _, err := resolveBelluScan(filepath.Join(root, "missing"), exe, root); err == nil {
		t.Fatal("missing configured path must make the scanner unavailable")
	}
	noExec := filepath.Join(root, "noexec")
	writeExe(t, noExec, 0o644)
	if _, err := resolveBelluScan(noExec, exe, root); err == nil {
		t.Fatal("non-executable configured path must make the scanner unavailable")
	}
	// A non-executable sibling is skipped.
	root2 := t.TempDir()
	writeExe(t, filepath.Join(root2, "bellu-scan"), 0o644)
	if got, err := resolveBelluScan("", filepath.Join(root2, "bellu"), root2); err == nil && got == filepath.Join(root2, "bellu-scan") {
		t.Fatalf("non-executable sibling must not be used: %q", got)
	}
}

// With no executable anywhere, startup logs a warning, nothing starts, and a
// project scan request answers 503 scanner_unavailable while other routes keep
// working (Requirement 13.6).
func TestScanRequestWhileUnavailableIs503(t *testing.T) {
	if _, _, ok := sandbox.Embedded(); ok {
		t.Skip("a bundled copy is present, so the scanner is available")
	}
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	missing := filepath.Join(t.TempDir(), "nope")
	env := map[string]string{"BELLU_SCANNERS_BELLUSCAN_PATH": missing}
	w.attachBelluScan(nopLog{}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if w.projectSubmitter() != nil {
		t.Fatal("scanner must not start without an executable")
	}

	next := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusOK) })
	h := scannerUnavailable(next, w, true)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/experimental/scans/projects", strings.NewReader("{}")))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"scanner_unavailable"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/api/experimental/scans/projects", nil),
		httptest.NewRequest(http.MethodPost, "/api/other", nil),
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s must pass through, got %d", r.Method, r.URL.Path, rec.Code)
		}
	}
	// Scanner switched off: no 503.
	rec = httptest.NewRecorder()
	scannerUnavailable(next, w, false).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/experimental/scans/projects", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("disabled scanner must pass through, got %d", rec.Code)
	}
}

// Removing a root deletes its bellu-scan cache and keeps its findings
// (Requirement 13.7).
func TestRootRemovalDeletesCacheKeepsFindings(t *testing.T) {
	ctx := context.Background()
	dir, root := t.TempDir(), t.TempDir()
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, dir, nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()

	bin := filepath.Join(t.TempDir(), "bellu-scan")
	writeExe(t, bin, 0o755)
	env := map[string]string{"BELLU_SCANNERS_BELLUSCAN_PATH": bin}
	w.attachBelluScan(nopLog{}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if w.projectSubmitter() == nil {
		t.Fatal("scanner must start")
	}

	if _, _, err := w.roots.Add(ctx, root, belluscan.SourceAPI); err != nil {
		t.Fatal(err)
	}
	f := findings.Finding{ID: "keep-1", RuleID: "r1", Title: "t", Category: "code_and_dependencies",
		Type: findings.TypeVulnerability, Severity: findings.SevHigh, AssetID: "asset1", Source: "bellu-scan"}
	if _, err := w.store.Report(ctx, findings.ScanRef{JobID: "j1"}, []findings.Finding{f}); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	cache := filepath.Join(dir, "run", "cache", hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "files.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if ok, err := w.roots.Remove(ctx, root); err != nil || !ok {
		t.Fatalf("remove: %v %v", ok, err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("cache survived root removal: %v", err)
	}
	if got, _, err := w.store.Get(ctx, "keep-1"); err != nil || got.ID != "keep-1" {
		t.Fatalf("finding lost after root removal: %+v %v", got, err)
	}
}
