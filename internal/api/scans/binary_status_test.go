package scans

import (
	"context"
	"net/http"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// listOnly is an Orchestrator that answers only List, which is all the scanner
// list handler calls.
type listOnly struct{ scanners.Orchestrator }

func (listOnly) List(context.Context, scanners.JobQuery) ([]scanners.Job, error) { return nil, nil }

func scannersBody(t *testing.T, d Deps) map[string]any {
	t.Helper()
	d.Orch = listOnly{}
	code, out := do(New(d, true), http.MethodGet, "/scanners", "")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	return out
}

func TestScannersBinaryUnavailable(t *testing.T) {
	out := scannersBody(t, Deps{
		Adapters: func() []scanners.Adapter { return nil },
		BinaryStatus: func() BinaryStatus {
			return BinaryStatus{Searched: []string{"/a", "/b"}, Setting: "scanner.bellu_scan_path"}
		},
	})
	if items, _ := out["items"].([]any); len(items) != 0 {
		t.Fatalf("items = %v, want empty", out["items"])
	}
	bs, _ := out["belluScan"].(map[string]any)
	if bs == nil || bs["available"] != false || bs["setting"] != "scanner.bellu_scan_path" {
		t.Fatalf("belluScan = %v", out["belluScan"])
	}
	if s, _ := bs["searched"].([]any); len(s) != 2 {
		t.Fatalf("searched = %v", bs["searched"])
	}
}

func TestScannersBinaryAvailableAndOmitted(t *testing.T) {
	out := scannersBody(t, Deps{
		Adapters:     func() []scanners.Adapter { return []scanners.Adapter{adapter{}} },
		BinaryStatus: func() BinaryStatus { return BinaryStatus{Available: true, Setting: "scanner.bellu_scan_path"} },
	})
	bs, _ := out["belluScan"].(map[string]any)
	if bs == nil || bs["available"] != true {
		t.Fatalf("belluScan = %v", out["belluScan"])
	}
	if s, ok := bs["searched"].([]any); !ok || len(s) != 0 {
		t.Fatalf("searched = %v, want []", bs["searched"])
	}
	items, _ := out["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %v, want only the adapter passed in Deps.Adapters", items)
	}
	if _, has := scannersBody(t, Deps{})["belluScan"]; has {
		t.Fatal("belluScan present without Deps.BinaryStatus")
	}
}
