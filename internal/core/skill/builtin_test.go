package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltinSkillsParse(t *testing.T) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		t.Fatal(err)
	}
	got := builtinSkills()
	if len(got) != len(entries) || len(got) == 0 {
		t.Fatalf("parsed %d of %d built-in skills", len(got), len(entries))
	}
	for _, s := range got {
		if s.Source != SourceBuiltin || s.Content == "" || s.Description == "" {
			t.Fatalf("bad built-in skill %+v", s)
		}
	}
}

func TestBuiltinsAreLowestPrecedence(t *testing.T) {
	root := t.TempDir()
	home, proj := filepath.Join(root, "home"), filepath.Join(root, "proj")
	writeFile(t, filepath.Join(proj, ".bellu", "skills", "report", "SKILL.md"), "---\nname: report\ndescription: mine\n---\n")
	res := Discover(Folders(home, proj, nil, WithBuiltins()))
	byName := map[string]Info{}
	for _, s := range res.Skills {
		byName[s.Name] = s
	}
	if byName["report"].Description != "mine" || byName["bellu"].Source != SourceBuiltin {
		t.Fatalf("skills = %+v", res.Skills)
	}
	if len(Discover(Folders(home, proj, nil)).Skills) != 1 {
		t.Fatal("built-ins must be opt-in")
	}
}

func TestCompatFoldersAndParentWalk(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	proj := filepath.Join(root, "work", "repo", "pkg")
	skill := func(dir, name, desc string) {
		writeFile(t, filepath.Join(dir, name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\nbody\n")
	}
	skill(filepath.Join(home, ".claude", "skills"), "a", "claude-global")
	skill(filepath.Join(home, ".agents", "skills"), "b", "agents-global")
	skill(filepath.Join(root, "work", "repo", ".claude", "skills"), "c", "parent-claude")
	skill(filepath.Join(root, "work", "repo", ".bellu", "skills"), "d", "parent-bellu")
	skill(filepath.Join(proj, ".bellu", "skills"), "d", "nearest")
	skill(filepath.Join(proj, ".agents", "skills"), "e", "agents-project")
	res := Discover(Folders(home, proj, nil))
	got := map[string]string{}
	for _, s := range res.Skills {
		got[s.Name] = s.Description
	}
	want := map[string]string{"a": "claude-global", "b": "agents-global", "c": "parent-claude", "d": "nearest", "e": "agents-project"}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("skill %s = %q, want %q (all %v)", k, got[k], v, got)
		}
	}
}

func TestProjectChainStopsAtHome(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "h", "u")
	chain := projectChain(home, filepath.Join(home, "code", "proj"))
	if len(chain) != 2 || chain[0] != filepath.Join(home, "code") || chain[1] != filepath.Join(home, "code", "proj") {
		t.Fatalf("chain = %v", chain)
	}
}

func TestScanNestedAndLooseFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "group", "deep", "SKILL.md"), "---\nname: deep\ndescription: nested\n---\n")
	writeFile(t, filepath.Join(root, "group", "deep", "inner", "SKILL.md"), "---\nname: hidden-inner\ndescription: x\n---\n")
	writeFile(t, filepath.Join(root, "loose.md"), "---\nname: loose\ndescription: flat file\n---\n")
	writeFile(t, filepath.Join(root, "node_modules", "x", "SKILL.md"), "---\nname: nm\ndescription: x\n---\n")
	writeFile(t, filepath.Join(root, ".hidden", "SKILL.md"), "---\nname: dot\ndescription: x\n---\n")
	res := Discover([]Folder{{Path: root, Source: SourceProject}})
	var names []string
	for _, s := range res.Skills {
		names = append(names, s.Name)
	}
	if len(names) != 2 || names[0] != "deep" || names[1] != "loose" {
		t.Fatalf("names = %v", names)
	}
}

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLooseFrontMatter(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "plain", "SKILL.md"), "Just instructions.\n")
	writeFile(t, filepath.Join(root, "nodesc", "SKILL.md"), "---\nname: named\n---\nbody\n")
	writeFile(t, filepath.Join(root, "flat.md"), "---\ndescription: flat one\n---\nx\n")
	res := Discover([]Folder{{Path: root, Source: SourceProject}})
	got := map[string]Info{}
	for _, s := range res.Skills {
		got[s.Name] = s
	}
	if len(res.Warnings) != 0 || got["plain"].Content != "Just instructions.\n" || got["named"].Path == "" || got["flat"].Description != "flat one" {
		t.Fatalf("skills=%+v warnings=%+v", res.Skills, res.Warnings)
	}
}

func TestBellucodeFolderIsRead(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	writeFile(t, filepath.Join(proj, ".bellucode", "skills", "old", "SKILL.md"), "---\nname: old\ndescription: d\n---\n")
	if res := Discover(Folders(filepath.Join(root, "home"), proj, nil)); len(res.Skills) != 1 || res.Skills[0].Name != "old" {
		t.Fatalf("skills=%+v", res.Skills)
	}
}
