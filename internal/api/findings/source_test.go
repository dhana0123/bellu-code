package findings

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

type fakeRoots []belluscan.Root

func (f fakeRoots) List() []belluscan.Root { return f }

type srcEnv struct {
	e    *env
	root string
	mux  *http.ServeMux
}

func newSrcEnv(t *testing.T, enabled bool) *srcEnv {
	t.Helper()
	e := newEnv(t, true)
	root := t.TempDir()
	mux := http.NewServeMux()
	MountSource(mux, e.store, fakeRoots{{Path: root}}, enabled)
	return &srcEnv{e: e, root: root, mux: mux}
}

func (s *srcEnv) assetID(t *testing.T) string {
	t.Helper()
	id, err := belluscan.TargetID(s.root)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (s *srcEnv) report(t *testing.T, id, asset string, ev []findings.EvidenceRef, details string) {
	t.Helper()
	f := findings.Finding{ID: id, RuleID: "r1", Title: "t", Category: "code_and_dependencies", Type: findings.TypeVulnerability,
		Severity: findings.SevHigh, AssetID: asset, Source: "s", Evidence: ev}
	if details != "" {
		f.Details = json.RawMessage(details)
	}
	if _, err := s.e.store.Report(context.Background(), findings.ScanRef{}, []findings.Finding{f}); err != nil {
		t.Fatal(err)
	}
}

func (s *srcEnv) get(target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
	return w
}

func TestSourceErrorMapping(t *testing.T) {
	s := newSrcEnv(t, true)
	asset := s.assetID(t)
	lines := []string{}
	for i := 1; i <= 20; i++ {
		lines = append(lines, "line"+string(rune('A'+i-1)))
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(s.root, "a.go"), []byte(strings.Join(lines, "\n")+"\n"), 0o644))
	must(os.WriteFile(filepath.Join(s.root, "bin.dat"), []byte("ab\x00cd"), 0o644))
	outside := filepath.Join(t.TempDir(), "secret.txt")
	must(os.WriteFile(outside, []byte("s\n"), 0o644))
	must(os.Symlink(outside, filepath.Join(s.root, "link.txt")))

	file := func(ref string, line int) []findings.EvidenceRef {
		return []findings.EvidenceRef{{Kind: "file", Ref: ref, Line: line}}
	}
	s.report(t, "ok", asset, file("a.go", 10), `{"end_line":11}`)
	s.report(t, "noloc", asset, nil, "")
	s.report(t, "binary", asset, file("bin.dat", 1), "")
	s.report(t, "missing", asset, file("gone.go", 1), "")
	s.report(t, "dotdot", asset, file("../etc/passwd", 1), "")
	s.report(t, "symlink", asset, file("link.txt", 1), "")
	s.report(t, "noroot", "other-asset", file("a.go", 1), "")

	cases := []struct {
		name, target string
		code         int
	}{
		{"unknown finding", "/nope/source", 404},
		{"no file location", "/noloc/source", 404},
		{"binary file", "/binary/source", 404},
		{"unreadable file", "/missing/source", 404},
		{"no scan root", "/noroot/source", 404},
		{"dotdot escape", "/dotdot/source", 403},
		{"symlink escape", "/symlink/source", 403},
		{"context too large", "/ok/source?context=51", 400},
		{"context negative", "/ok/source?context=-1", 400},
		{"context not a number", "/ok/source?context=x", 400},
		{"ok", "/ok/source", 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := s.get(Prefix + c.target)
			if w.Code != c.code {
				t.Fatalf("status %d, want %d: %s", w.Code, c.code, w.Body)
			}
			if c.code == 400 && !strings.Contains(w.Body.String(), `"field":"context"`) {
				t.Fatalf("400 does not name context: %s", w.Body)
			}
		})
	}

	var win SourceWindow
	if err := json.Unmarshal(s.get(Prefix+"/ok/source?context=2").Body.Bytes(), &win); err != nil {
		t.Fatal(err)
	}
	if win.FirstLine != 8 || win.StartLine != 10 || win.EndLine != 11 || len(win.Lines) != 6 || win.Path != "a.go" || win.Truncated {
		t.Fatalf("window %+v", win)
	}

	// full=1 returns every line of the file and still marks the finding's lines.
	var whole SourceWindow
	if err := json.Unmarshal(s.get(Prefix+"/ok/source?full=1").Body.Bytes(), &whole); err != nil {
		t.Fatal(err)
	}
	if whole.FirstLine != 1 || whole.StartLine != 10 || whole.EndLine != 11 || len(whole.Lines) != 20 || whole.Lines[19] != "lineT" || whole.Truncated {
		t.Fatalf("whole file %+v", whole)
	}
	if w := s.get(Prefix + "/ok/source?full=maybe"); w.Code != 400 || !strings.Contains(w.Body.String(), `"field":"full"`) {
		t.Fatalf("bad full: %d %s", w.Code, w.Body)
	}
}

func TestSourceFullFileOverLimitIsCut(t *testing.T) {
	s := newSrcEnv(t, true)
	asset := s.assetID(t)
	line := strings.Repeat("x", 99) + "\n" // 100 bytes per line
	big := strings.Repeat(line, maxSourceBytes/100+50)
	if err := os.WriteFile(filepath.Join(s.root, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	s.report(t, "big", asset, []findings.EvidenceRef{{Kind: "file", Ref: "big.txt", Line: 3}}, "")
	var win SourceWindow
	if err := json.Unmarshal(s.get(Prefix+"/big/source?full=true").Body.Bytes(), &win); err != nil {
		t.Fatal(err)
	}
	if !win.Truncated || len(win.Lines) == 0 || len(win.Lines) > maxSourceBytes/100 {
		t.Fatalf("lines %d truncated %v", len(win.Lines), win.Truncated)
	}
	for i, l := range win.Lines {
		if len(l) != 99 {
			t.Fatalf("line %d has %d bytes; the partial last line must be dropped", i+1, len(l))
		}
	}
}

func TestSourceFlagOff(t *testing.T) {
	s := newSrcEnv(t, false)
	if w := s.get(Prefix + "/x/source"); w.Code != 404 {
		t.Fatalf("status %d", w.Code)
	}
}
