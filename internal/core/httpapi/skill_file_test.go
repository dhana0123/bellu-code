package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/skill"
)

func TestSkillFileGetAndSave(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dir, ".bellu", "skills")
	file := filepath.Join(dir, "deploy", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := "---\nname: deploy\ndescription: Ship it\n---\nOld steps\n"
	if err := os.WriteFile(file, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	e.core.d.Skills = func() skill.Result {
		return skill.Discover([]skill.Folder{{Source: skill.SourceBuiltin}, {Path: dir, Source: skill.SourceProject}})
	}
	rec := e.do("GET", "/api/skill/deploy/file", "")
	if rec.Code != 200 {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if f := decode[SkillFile](t, rec); f.Text != orig || !f.Editable || f.Path != file {
		t.Fatalf("file = %+v", f)
	}
	body, _ := json.Marshal(SkillFileUpdate{Text: "---\nname: deploy\ndescription: Ship it now\n---\nNew steps\n"})
	rec = e.do("PUT", "/api/skill/deploy/file", string(body))
	if rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if info := decode[skill.Info](t, rec); info.Description != "Ship it now" || info.Content != "New steps\n" {
		t.Fatalf("info = %+v", info)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", st.Mode().Perm())
	}
	bad, _ := json.Marshal(SkillFileUpdate{Text: "---\nname: [x\n---\n"})
	if rec := e.do("PUT", "/api/skill/deploy/file", string(bad)); rec.Code != 400 {
		t.Fatalf("bad front matter: %d", rec.Code)
	}
	if data, _ := os.ReadFile(file); string(data) == "---\nname: [x\n---\n" {
		t.Fatal("a bad file was written")
	}
	// A built-in skill opens as a full SKILL.md and saves as the user's own copy.
	f := decode[SkillFile](t, e.do("GET", "/api/skill/bellu/file", ""))
	copyPath := filepath.Join(e.core.d.Home, ".config", "bellu", "skills", "bellu", "SKILL.md")
	if !f.Editable || f.SaveTo != copyPath || skill.CheckFile([]byte(f.Text)) != nil {
		t.Fatalf("built-in get = %+v", f)
	}
	if e.core.d.Home == "" {
		t.Skip("no home folder in the test env")
	}
	e.core.d.Skills = func() skill.Result {
		return skill.Discover(skill.Folders(e.core.d.Home, e.dir, nil, skill.WithBuiltins()))
	}
	mine, _ := json.Marshal(SkillFileUpdate{Text: "---\nname: bellu\ndescription: My guide\n---\nMine\n"})
	rec = e.do("PUT", "/api/skill/bellu/file", string(mine))
	if rec.Code != 200 {
		t.Fatalf("built-in save: %d %s", rec.Code, rec.Body)
	}
	if info := decode[skill.Info](t, rec); info.Source != skill.SourceGlobal || info.Path != copyPath || info.Content != "Mine\n" {
		t.Fatalf("copy = %+v", info)
	}
	if rec := e.do("GET", "/api/skill/nope/file", ""); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	entries, _ := os.ReadDir(filepath.Dir(file))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}
