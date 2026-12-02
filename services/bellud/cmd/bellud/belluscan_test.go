package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bellu/bellucode/services/bellud/internal/graph/identity"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
)

// Env roots seed the store and a root added at runtime resolves at once
// (Requirements 33.10, 33.11).
func TestScanRootStoreSeedsAndResolves(t *testing.T) {
	dir, repo, later := t.TempDir(), t.TempDir(), t.TempDir()
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, dir, []string{repo})
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	if r, ok := w.roots.Get(repo); !ok || r.Source != belluscan.SourceEnv {
		t.Fatalf("env root not seeded: %+v %v", r, ok)
	}
	res := resolveTargetFrom(w.roots.Roots)
	id, _ := identity.Hash("repository", map[string]string{"path": later})
	if _, ok, _ := res(context.Background(), scanners.TargetRepository, string(id)); ok {
		t.Fatal("root resolved before it was added")
	}
	if _, _, err := w.roots.Add(context.Background(), later, belluscan.SourceAPI); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := res(context.Background(), scanners.TargetRepository, string(id)); !ok || got.Path != later {
		t.Fatalf("added root does not resolve: %+v %v", got, ok)
	}
}

// With no binary and no flag bellu-scan stays off; a kept Kind needs its flag
// (Requirement 38.1), and then the project service and its adapters exist.
func TestAttachBelluScanOffAndOn(t *testing.T) {
	dir := t.TempDir()
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, dir, nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	w.attachBelluScan(nopLog{}, lookup)
	if w.projectSubmitter() != nil {
		t.Fatal("project scans must be off with no Kind enabled")
	}
	bin := filepath.Join(t.TempDir(), "bellu-scan")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"BELLUCODE_SCANNERS_BELLUSCAN_SBOM": "true", "BELLUCODE_SCANNERS_BELLUSCAN_PATH": bin}
	w.attachBelluScan(nopLog{}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if w.projectSubmitter() == nil {
		t.Fatal("project scans must start with a Kind enabled")
	}
	found := false
	for _, a := range w.scannerList() {
		if a.Info().Name == belluscan.Name && a.Kind() == scanners.KindSBOM {
			found = true
		}
	}
	if !found {
		t.Fatal("bellu-scan sbom adapter not registered")
	}
}

// The retired Kinds (secret, code, misconfiguration, ai_inventory, posture)
// register by default once a bellu-scan binary resolves, and the code status
// then comes from bellu-scan (Req 38.3). sbom and vulnerability keep their
// Legacy_Adapter and stay off.
func TestAttachBelluScanRetiredKindsDefaultOn(t *testing.T) {
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	if _, ok := w.codeStatus(context.Background()); ok {
		t.Fatal("code status must be absent before bellu-scan is attached")
	}
	bin := filepath.Join(t.TempDir(), "bellu-scan")
	script := "#!/bin/sh\necho 'bellu-scan 1.2.3 (rule pack 2025.1.0)'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"BELLUCODE_SCANNERS_BELLUSCAN_PATH": bin}
	w.attachBelluScan(nopLog{}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	kinds := map[scanners.Kind]bool{}
	for _, a := range w.scannerList() {
		kinds[a.Kind()] = a.Info().Name == belluscan.Name
	}
	for _, k := range []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindMisconfiguration, scanners.KindAIInventory, scanners.KindPosture} {
		if !kinds[k] {
			t.Fatalf("%s must be served by bellu-scan: %v", k, kinds)
		}
	}
	if kinds[scanners.KindSBOM] || kinds[scanners.KindVulnerability] {
		t.Fatalf("sbom and vulnerability keep their Legacy_Adapter and must stay off by default: %v", kinds)
	}
	st, ok := w.codeStatus(context.Background())
	if !ok || !st.BinaryFound || st.Version != "1.2.3" || !st.DeprecatedBinaryFound || st.DeprecatedVersion != "1.2.3" {
		t.Fatalf("code status = %+v %v", st, ok)
	}
}
