// Package skill discovers SKILL.md files and parses their YAML front matter.
package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Info is one loaded skill, as listed by GET /api/skill.
type Info struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Content     string `json:"content"`
}

// Warning describes one skipped skill file.
type Warning struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Result is the skill list payload: valid skills plus warnings for skipped files.
type Result struct {
	Skills   []Info    `json:"skills"`
	Warnings []Warning `json:"warnings"`
}

// Folders returns the skill folders in precedence order (lowest first):
// the global folder, the project folder, then the configured extra folders.
// Relative extra folders resolve against projectDir; a leading "~" is the home directory.
func Folders(home, projectDir string, extra []string) []string {
	out := []string{
		filepath.Join(home, ".config", "bellu", "skills"),
		filepath.Join(projectDir, ".bellu", "skills"),
	}
	for _, e := range extra {
		switch {
		case e == "":
			continue
		case e == "~" || strings.HasPrefix(e, "~/"):
			e = filepath.Join(home, strings.TrimPrefix(e, "~"))
		case !filepath.IsAbs(e):
			e = filepath.Join(projectDir, e)
		}
		out = append(out, filepath.Clean(e))
	}
	return out
}

// Parse reads the YAML front matter and body of one SKILL.md document.
// It fails when the front matter is missing or malformed, or lacks name or description.
func Parse(data []byte) (name, description, body string, err error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return "", "", "", errors.New("missing YAML front matter")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", "", "", errors.New("unterminated YAML front matter")
	}
	fm := strings.Join(lines[1:end], "\n")
	after := strings.Join(lines[end+1:], "\n")
	var meta map[string]any
	dec := yaml.NewDecoder(bytes.NewReader([]byte(fm)))
	if err := dec.Decode(&meta); err != nil && !errors.Is(err, io.EOF) {
		return "", "", "", fmt.Errorf("invalid YAML front matter: %v", err)
	}
	name = scalar(meta["name"])
	description = scalar(meta["description"])
	switch {
	case name == "" && description == "":
		return "", "", "", errors.New("missing name and description")
	case name == "":
		return "", "", "", errors.New("missing name")
	case description == "":
		return "", "", "", errors.New("missing description")
	}
	return name, description, after, nil
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(x)
	}
	return ""
}

// Discover loads skills from the given folders (lowest precedence first).
// Each folder holds one subfolder per skill with a SKILL.md inside. A skill in a
// later folder replaces one with the same name from an earlier folder. Missing
// folders are ignored. Unreadable or invalid files become warnings and never stop
// other skills from loading. Skills are sorted by name, warnings by path.
func Discover(folders []string) Result {
	byName := map[string]Info{}
	res := Result{Skills: []Info{}, Warnings: []Warning{}}
	for _, folder := range folders {
		entries, err := os.ReadDir(folder)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				res.Warnings = append(res.Warnings, Warning{Path: folder, Message: err.Error()})
			}
			continue
		}
		for _, e := range entries {
			dir := filepath.Join(folder, e.Name())
			file := filepath.Join(dir, "SKILL.md")
			st, err := os.Stat(file)
			if err != nil || st.IsDir() {
				continue // not a skill folder
			}
			data, err := os.ReadFile(file)
			if err != nil {
				res.Warnings = append(res.Warnings, Warning{Path: file, Message: err.Error()})
				continue
			}
			name, desc, body, err := Parse(data)
			if err != nil {
				res.Warnings = append(res.Warnings, Warning{Path: file, Message: err.Error()})
				continue
			}
			byName[name] = Info{Name: name, Description: desc, Path: file, Content: body}
		}
	}
	for _, s := range byName {
		res.Skills = append(res.Skills, s)
	}
	sort.Slice(res.Skills, func(i, j int) bool { return res.Skills[i].Name < res.Skills[j].Name })
	sort.Slice(res.Warnings, func(i, j int) bool { return res.Warnings[i].Path < res.Warnings[j].Path })
	return res
}
