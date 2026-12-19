package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func writeSkill(t *rapid.T, dir, name, desc string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: " + desc + "\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 3: Discovery folder precedence is cache, global, plugin, project, config
// **Validates: Requirements 1.7, 2.2, 2.5**
func TestProperty3DiscoveryFolderPrecedence(t *testing.T) {
	kinds := []string{SourceCache, SourceGlobal, SourcePlugin, SourceProject, SourceConfig}
	rapid.Check(t, func(rt *rapid.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		proj := filepath.Join(root, "proj")
		plug := filepath.Join(root, "plug")
		cache := CacheDir(home)
		dirs := map[string]string{
			SourceGlobal:  filepath.Join(home, ".config", "bellu", "skills"),
			SourcePlugin:  filepath.Join(plug, "skills"),
			SourceProject: filepath.Join(proj, ".bellu", "skills"),
			SourceConfig:  filepath.Join(proj, "extra"),
		}
		names := []string{"alpha", "beta", "gamma", "delta"}
		want := map[string]string{}
		for _, n := range names {
			for i, k := range kinds {
				if !rapid.Bool().Draw(rt, n+"-"+k) {
					continue
				}
				if k == SourceCache {
					writeSkill(rt, filepath.Join(cache, n, "1.0.0"), n, k)
				} else {
					writeSkill(rt, filepath.Join(dirs[k], n), n, k)
				}
				want[n] = kinds[i]
			}
		}
		folders := Folders(home, proj, []string{"extra"}, WithCache(cache), WithPlugin("p", plug, "skills"))
		res := Discover(folders)
		got := map[string]Info{}
		for _, s := range res.Skills {
			got[s.Name] = s
		}
		if len(got) != len(want) {
			rt.Fatalf("skills = %v, want %v", got, want)
		}
		for n, k := range want {
			if got[n].Source != k || got[n].Description != k {
				rt.Fatalf("%s: source %q desc %q, want %q", n, got[n].Source, got[n].Description, k)
			}
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 4: Plugin skill folders outside the plugin's working directory are rejected
// **Validates: Requirements 2.1, 2.3**
func TestProperty4PluginFolderContainment(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		root := t.TempDir()
		work := filepath.Join(root, "work")
		outside := filepath.Join(root, "outside")
		for _, d := range []string{work, filepath.Join(work, "in"), outside} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				rt.Fatal(err)
			}
		}
		sub := rapid.StringMatching(`[a-z]{1,6}`).Draw(rt, "sub")
		var raw string
		var accept bool
		switch rapid.IntRange(0, 5).Draw(rt, "kind") {
		case 0: // relative, inside
			raw, accept = filepath.Join("in", sub), true
		case 1: // absolute, inside
			raw, accept = filepath.Join(work, "in", sub), true
		case 2: // .. escape
			raw, accept = filepath.Join("..", "outside", sub), false
		case 3: // absolute outside
			raw, accept = filepath.Join(outside, sub), false
		case 4: // symlink inside pointing outside
			if err := os.Symlink(outside, filepath.Join(work, "link")); err != nil {
				rt.Fatal(err)
			}
			raw, accept = filepath.Join("link", sub), false
		default: // symlink inside pointing inside
			if err := os.Symlink(filepath.Join(work, "in"), filepath.Join(work, "link")); err != nil {
				rt.Fatal(err)
			}
			raw, accept = filepath.Join("link", sub), true
		}
		// Plant a skill at the resolved target so acceptance is observable.
		target := raw
		if !filepath.IsAbs(target) {
			target = filepath.Join(work, target)
		}
		writeSkill(rt, filepath.Join(target, "s1"), "s1", "d")
		folders := Folders(filepath.Join(root, "home"), filepath.Join(root, "proj"), nil, WithPlugin("myplug", work, raw))
		res := Discover(folders)
		if accept {
			if len(res.Skills) != 1 || res.Skills[0].Source != SourcePlugin || len(res.Warnings) != 0 {
				rt.Fatalf("raw %q: want accepted, got %+v", raw, res)
			}
			return
		}
		if len(res.Skills) != 0 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].Message, "myplug") {
			rt.Fatalf("raw %q: want rejected with plugin name, got %+v", raw, res)
		}
	})
}

func TestFilterSetsEnabled(t *testing.T) {
	res := Filter(Result{Skills: []Info{{Name: "a"}, {Name: "b"}}}, []string{"b"})
	if !res.Skills[0].Enabled || res.Skills[1].Enabled {
		t.Fatalf("got %+v", res.Skills)
	}
}

func TestCachedFoldersNewestVersion(t *testing.T) {
	c := t.TempDir()
	for _, v := range []string{"1.2.0", "1.10.0", "1.9.0"} {
		os.MkdirAll(filepath.Join(c, "x", v), 0o755)
	}
	got := CachedFolders(c)
	if len(got) != 1 || filepath.Base(got[0]) != "1.10.0" {
		t.Fatalf("got %v", got)
	}
}
