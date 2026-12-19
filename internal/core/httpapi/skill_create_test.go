package httpapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/skill"
)

func TestSkillCreate(t *testing.T) {
	e := newEnv(t)
	e.core.d.Skills = func() skill.Result {
		return skill.Discover(skill.Folders(e.core.d.Home, e.dir, nil, skill.WithBuiltins()))
	}
	rec := e.do("POST", "/api/skill", `{"name":"test"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	info := decode[skill.Info](t, rec)
	want := filepath.Join(e.core.d.Home, ".config", "bellu", "skills", "test", "SKILL.md")
	if info.Name != "test" || info.Path != want || info.Source != skill.SourceGlobal || info.Description == "" {
		t.Fatalf("info = %+v", info)
	}
	if rec := e.do("POST", "/api/skill", `{"name":"test"}`); rec.Code != 409 {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/skill", `{"name":"bellu"}`); rec.Code != 409 {
		t.Fatalf("built-in name: %d", rec.Code)
	}
	rec = e.do("POST", "/api/skill", `{"name":"proj","description":"Use: when \"x\"","scope":"project"}`)
	if rec.Code != 201 || decode[skill.Info](t, rec).Description != `Use: when "x"` {
		t.Fatalf("project: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(e.dir, ".bellu", "skills", "proj", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"name":"../x"}`, `{"name":""}`, `{"name":"a/b"}`, `{"name":"ok","scope":"elsewhere"}`} {
		if rec := e.do("POST", "/api/skill", body); rec.Code != 400 {
			t.Fatalf("%s: %d", body, rec.Code)
		}
	}
}
