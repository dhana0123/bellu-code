package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// recLog records log lines.
type recLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *recLog) Println(v ...any) {
	l.mu.Lock()
	l.lines = append(l.lines, fmt.Sprintln(v...))
	l.mu.Unlock()
}

// fakeAdapter is a minimal adapter of one Kind and target type.
type fakeAdapter struct {
	scanners.Adapter
	kind scanners.Kind
	name string
}

func (f fakeAdapter) Kind() scanners.Kind { return f.kind }

func (f fakeAdapter) Applies(t scanners.TargetType) bool { return t == scanners.TargetCloudAccount }

// Feature: retire-legacy-scanners, Property 5: Internal adapters stay out of the list.
// **Validates: Requirements 5.1, 5.2**
func TestScannerListExcludesInternalAdapters(t *testing.T) {
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	rapid.Check(t, func(rt *rapid.T) {
		listed := rapid.IntRange(0, 5).Draw(rt, "listed")
		w.mu.Lock()
		w.adapters = nil
		for i := 0; i < listed; i++ {
			w.adapters = append(w.adapters, fakeAdapter{kind: scanners.KindSBOM, name: fmt.Sprint(i)})
		}
		w.mu.Unlock()
		for i := rapid.IntRange(0, 5).Draw(rt, "internal"); i > 0; i-- {
			w.registerInternal(fakeAdapter{kind: scanners.KindDataClassification})
		}
		if got := w.scannerList(); len(got) != listed {
			rt.Fatalf("scannerList has %d adapters, want %d", len(got), listed)
		}
	})
}

// No binary: empty list, one warning naming the searched paths and the setting,
// and an unavailable status listing those paths.
func TestAttachBelluScanNoBinary(t *testing.T) {
	get, lookup := envOf("security_findings")
	dir := t.TempDir()
	w := openFindings(nopLog{}, get, lookup, dir, nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	missing := filepath.Join(t.TempDir(), "missing-bellu-scan")
	env := map[string]string{"BELLU_SCANNERS_BELLUSCAN_PATH": missing}
	log := &recLog{}
	w.attachBelluScan(log, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if n := len(w.scannerList()); n != 0 {
		t.Fatalf("scanner list has %d adapters, want 0", n)
	}
	if len(log.lines) != 1 || !strings.Contains(log.lines[0], missing) || !strings.Contains(log.lines[0], "scanner.bellu_scan_path") {
		t.Fatalf("want one warning naming the path and setting, got %q", log.lines)
	}
	st := w.binaryStatus()
	if st.Available || len(st.Searched) != 1 || st.Searched[0] != missing || st.Setting != "scanner.bellu_scan_path" {
		t.Fatalf("status = %+v", st)
	}
	var nilW *findingsWiring
	if nilW.binaryStatus().Available {
		t.Fatal("nil wiring must report unavailable")
	}
}

// belluScanSearched lists the candidates resolveBelluScan tries, in order.
func TestBelluScanSearchedOrder(t *testing.T) {
	got := belluScanSearched("", "/opt/bellu/bellu", "/data")
	want := []string{"/opt/bellu/bellu-scan", "/data/bin/bellu-scan"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("searched = %v, want %v", got, want)
	}
	if got := belluScanSearched("/x/y", "/opt/bellu/bellu", "/data"); len(got) != 1 || got[0] != "/x/y" {
		t.Fatalf("configured path must be searched alone: %v", got)
	}
}

// A binary resolves: status is available, and a kind set to false registers nothing.
func TestAttachBelluScanKindOff(t *testing.T) {
	get, lookup := envOf("security_findings")
	w := openFindings(nopLog{}, get, lookup, t.TempDir(), nil)
	if w == nil {
		t.Fatal("wiring must start")
	}
	defer func() { w.stop(); w.release() }()
	bin := filepath.Join(t.TempDir(), "bellu-scan")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'bellu-scan 1.2.3 (rule pack 2025.1.0)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"BELLU_SCANNERS_BELLUSCAN_PATH": bin, "BELLU_SCANNERS_BELLUSCAN_SECRET": "false"}
	w.attachBelluScan(nopLog{}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if !w.binaryStatus().Available {
		t.Fatal("status must be available")
	}
	list := w.scannerList()
	if len(list) == 0 {
		t.Fatal("adapters must register")
	}
	for _, a := range list {
		if a.Kind() == scanners.KindSecret {
			t.Fatal("secret was set to false but registered")
		}
	}
}
