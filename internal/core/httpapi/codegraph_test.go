package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/codegraph"
)

func TestCodeGraphBuildRoute(t *testing.T) {
	e := newEnv(t)
	const path = "/api/experimental/graph/code/build"

	if rec := e.do("POST", path, `{}`); rec.Code != 503 {
		t.Fatalf("no builder: %d %s", rec.Code, rec.Body)
	}

	var gotRoot string
	e.core.d.CodeBuild = func(_ context.Context, root string) (codegraph.BuildReport, error) {
		gotRoot = root
		return codegraph.BuildReport{RepoID: "r1", Status: codegraph.StatusSuccessWithWarnings, Entities: 3,
			Skipped: []codegraph.SkippedFile{{Path: "a.go", Cause: "bad"}}}, nil
	}
	rec := e.do("POST", path, `{}`)
	if rec.Code != 200 {
		t.Fatalf("build: %d %s", rec.Code, rec.Body)
	}
	if rep := decode[codegraph.BuildReport](t, rec); rep.Status != codegraph.StatusSuccessWithWarnings || rep.Entities != 3 || len(rep.Skipped) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if gotRoot != e.dir {
		t.Fatalf("default root = %q, want %q", gotRoot, e.dir)
	}

	if rec = e.do("POST", path, `{"path":"`+e.dir+`/missing"}`); rec.Code != 400 {
		t.Fatalf("missing dir: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("POST", path, `{"path":1}`); rec.Code != 400 {
		t.Fatalf("bad type: %d", rec.Code)
	}

	e.core.d.CodeBuild = func(context.Context, string) (codegraph.BuildReport, error) {
		return codegraph.BuildReport{}, errors.New("boom")
	}
	rec = e.do("POST", path, `{}`)
	if rep := decode[codegraph.BuildReport](t, rec); rec.Code != 200 || rep.Status != codegraph.StatusFailed || rep.Cause != "boom" {
		t.Fatalf("failed build: %d %+v", rec.Code, rep)
	}
}
