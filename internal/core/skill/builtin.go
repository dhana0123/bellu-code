package skill

import (
	"embed"
	"path"
	"sort"
	"strings"
)

//go:embed builtin/*.md
var builtinFS embed.FS

// builtinPathPrefix marks the Path of a skill that ships with Bellu Code.
const builtinPathPrefix = "builtin://"

// builtinSkills returns the skills that ship with Bellu Code, sorted by name.
// The embedded files are fixed at build time, so a file that fails to parse
// is a bug caught by the tests and is skipped here.
func builtinSkills() []Info {
	entries, _ := builtinFS.ReadDir("builtin")
	var out []Info
	for _, e := range entries {
		data, err := builtinFS.ReadFile(path.Join("builtin", e.Name()))
		if err != nil {
			continue
		}
		name, desc, body, err := Parse(data)
		if err != nil {
			continue
		}
		out = append(out, Info{Name: name, Description: desc, Content: body, Enabled: true, Source: SourceBuiltin,
			Path: builtinPathPrefix + strings.TrimSuffix(e.Name(), ".md") + "/SKILL.md"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
