package skill

import (
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 24: Skill loading skips only bad files
// **Validates: Requirements 10.13**
func TestProperty24SkillLoadingSkipsOnlyBadFiles(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		root := t.TempDir()
		n := rapid.IntRange(0, 12).Draw(rt, "count")

		valid := map[string]string{} // name -> description
		invalid := map[string]bool{} // SKILL.md path
		for i := 0; i < n; i++ {
			dir := filepath.Join(root, "s"+string(rune('a'+i)))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				rt.Fatal(err)
			}
			file := filepath.Join(dir, "SKILL.md")
			name := "skill-" + rapid.StringMatching(`[a-z][a-z0-9]{0,7}`).Draw(rt, "name") + string(rune('a'+i))
			desc := rapid.StringMatching(`[A-Za-z][A-Za-z0-9]{0,7}( [A-Za-z0-9]{1,8}){0,3}`).Draw(rt, "desc")
			body := rapid.StringMatching(`[A-Za-z0-9 \n]{0,40}`).Draw(rt, "body")

			var content string
			switch rapid.IntRange(0, 5).Draw(rt, "kind") {
			case 0, 1, 2: // valid
				content = "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body
				valid[name] = desc
			case 3: // no name: the folder name is used
				content = "---\ndescription: " + desc + "\n---\n" + body
				valid[filepath.Base(dir)] = desc
			case 4: // unterminated front matter
				content = "---\nname: " + name + "\n" + body
				invalid[file] = true
			default: // malformed YAML
				content = "---\nname: [" + name + "\n---\n" + body
				invalid[file] = true
			}
			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				rt.Fatal(err)
			}
		}

		res := Discover([]Folder{{Path: root, Source: SourceGlobal}})

		got := map[string]string{}
		for _, s := range res.Skills {
			got[s.Name] = s.Description
		}
		if len(got) != len(valid) || len(res.Skills) != len(valid) {
			rt.Fatalf("skills = %v, want %v", got, valid)
		}
		for name, desc := range valid {
			if g, ok := got[name]; !ok || g != desc {
				rt.Fatalf("skill %q: got %q (present=%v), want %q", name, g, ok, desc)
			}
		}
		warned := map[string]bool{}
		for _, w := range res.Warnings {
			warned[w.Path] = true
		}
		if len(warned) != len(invalid) {
			rt.Fatalf("warnings = %v, want paths %v", warned, invalid)
		}
		for p := range invalid {
			if !warned[p] {
				rt.Fatalf("invalid file %s not reported", p)
			}
		}
	})
}
