package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
)

func runCodeGraph(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runCLI(append([]string{"code-graph"}, args...), cliEnv{stdout: &out, stderr: &errb, getenv: func(string) string { return "" }})
	return code, out.String(), errb.String()
}

func stubBuild(t *testing.T, probeBase string, rep codegraph.BuildReport, err error) *string {
	t.Helper()
	oldProbe, oldLocal := serverProbe, localBuild
	t.Cleanup(func() { serverProbe, localBuild = oldProbe, oldLocal })
	root := new(string)
	serverProbe = func(cliEnv, string) (string, string, error) { return probeBase, "", nil }
	localBuild = func(_ context.Context, r string) (codegraph.BuildReport, error) { *root = r; return rep, err }
	return root
}

func TestCodeGraphBuildLocal(t *testing.T) {
	dir := t.TempDir()
	for _, st := range []string{codegraph.StatusSuccess, codegraph.StatusSuccessWithWarnings} {
		root := stubBuild(t, "", codegraph.BuildReport{RepoID: "r1", Status: st, Entities: 3, Relations: 2, Retired: 1}, nil)
		code, out, _ := runCodeGraph(t, "build", dir)
		if code != 0 || *root != dir {
			t.Fatalf("%s: code %d root %q", st, code, *root)
		}
		for _, want := range []string{"repo r1", "written 3 entities, 2 relations; retired 1", "status " + st} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output %q lacks %q", st, out, want)
			}
		}
	}
}

func TestCodeGraphBuildFailedExitsOne(t *testing.T) {
	stubBuild(t, "", codegraph.BuildReport{RepoID: "r1", Status: codegraph.StatusFailed, Cause: "walk broke"}, context.Canceled)
	code, out, errs := runCodeGraph(t, "build", t.TempDir())
	if code != 1 || !strings.Contains(errs, "walk broke") || !strings.Contains(out, "status failed") {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

func TestCodeGraphBuildViaServer(t *testing.T) {
	dir := t.TempDir()
	var got httpapi.CodeBuildRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != httpapi.CodeBuildPath {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(codegraph.BuildReport{RepoID: "srv", Status: codegraph.StatusSuccess, Entities: 5})
	}))
	defer srv.Close()
	stubBuild(t, srv.URL, codegraph.BuildReport{}, context.Canceled) // local must not run
	code, out, errs := runCodeGraph(t, "build", dir)
	if code != 0 || got.Path != dir || !strings.Contains(out, "repo srv") {
		t.Fatalf("code %d path %q out %q err %q", code, got.Path, out, errs)
	}
}

func TestCodeGraphBuildServerFailedReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(codegraph.BuildReport{Status: codegraph.StatusFailed, Cause: "apply failed"})
	}))
	defer srv.Close()
	stubBuild(t, srv.URL, codegraph.BuildReport{}, nil)
	if code, _, errs := runCodeGraph(t, "build", t.TempDir()); code != 1 || !strings.Contains(errs, "apply failed") {
		t.Fatalf("code %d err %q", code, errs)
	}
}

func TestCodeGraphBuildUsage(t *testing.T) {
	stubBuild(t, "", codegraph.BuildReport{}, nil)
	for _, args := range [][]string{{}, {"nope"}, {"build"}, {"build", "a", "b"}, {"build", "--bad", "x"}} {
		if code, _, _ := runCodeGraph(t, args...); code != 2 {
			t.Errorf("%v: code %d, want 2", args, code)
		}
	}
	if code, _, errs := runCodeGraph(t, "build", "/definitely/not/here"); code != 1 || !strings.Contains(errs, "not a directory") {
		t.Errorf("missing dir: code %d err %q", code, errs)
	}
}
