package httpapi

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

func skillEnabled(t *testing.T, e *env, name string) bool {
	t.Helper()
	for _, s := range decode[skill.Result](t, e.do("GET", "/api/skill", "")).Skills {
		if s.Name == name {
			return s.Enabled
		}
	}
	t.Fatalf("skill %s not listed", name)
	return false
}

func TestSkillUpdateDisableEnable(t *testing.T) {
	e := refsEnv(t)
	src := tool.NewEnabledSkills(e.core.skillResult, func() []string { return e.core.cfg().DisabledSkills })
	if !skillEnabled(t, e, "alpha") {
		t.Fatal("alpha should start enabled")
	}
	rec := e.do("PATCH", "/api/skill/alpha", `{"enabled":false}`)
	if rec.Code != 200 {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	if info := decode[skill.Info](t, rec); info.Name != "alpha" || info.Enabled {
		t.Fatalf("info = %+v", info)
	}
	if skillEnabled(t, e, "alpha") || !skillEnabled(t, e, "beta") {
		t.Fatal("list should show only alpha disabled")
	}
	if _, ok := src.Skill("alpha"); ok {
		t.Fatal("skill tool loaded a disabled skill")
	}
	if _, ok := src.Skill("beta"); !ok {
		t.Fatal("beta should load")
	}
	rec = e.do("PATCH", "/api/skill/alpha", `{"enabled":true}`)
	if rec.Code != 200 || !decode[skill.Info](t, rec).Enabled {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	if !skillEnabled(t, e, "alpha") {
		t.Fatal("alpha should be enabled again")
	}
	if _, ok := src.Skill("alpha"); !ok {
		t.Fatal("skill tool should load alpha again")
	}
}

func TestSkillUpdateUnknown(t *testing.T) {
	e := refsEnv(t)
	if rec := e.do("PATCH", "/api/skill/nope", `{"enabled":false}`); rec.Code != 404 {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
}
