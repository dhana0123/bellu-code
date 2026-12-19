// Package command holds slash commands: built-ins, custom command files and the merge rules.
package command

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

// Entry is one slash command.
type Entry struct {
	Name        string
	Description string
	Source      string
	// Plugin names the plugin a skill command came from.
	Plugin   string
	Hint     string
	Template string
	Agent    string
	Model    string
	Subagent *bool
}

// Warning reports a command file that could not be loaded.
type Warning struct {
	Path    string
	Message string
}

// Builtins returns the built-in commands.
func Builtins() []Entry {
	return []Entry{
		{
			Name:        "review",
			Description: "Review code changes and report findings",
			Source:      "builtin",
			Hint:        "[commit, branch or path]",
			Template: "Review the code changes described below and report what you find.\n\n" +
				"Target: $ARGUMENTS\n\n" +
				"If no target is given, review the uncommitted changes in the working tree. Read the diff and the surrounding code, " +
				"then list problems ordered by severity: correctness bugs, security issues, missing tests and unclear code. " +
				"Cite file and line for each finding and suggest a concrete fix. Do not edit files unless asked.",
		},
		{
			Name:        "init",
			Description: "Create or update the project's AGENTS.md guide",
			Source:      "builtin",
			Hint:        "[focus]",
			Template: "Explore this project and write an AGENTS.md file at its root that helps a coding agent work here.\n\n" +
				"Cover the build, test and lint commands, the layout of the main directories, coding conventions and any pitfalls you notice. " +
				"Keep it short and specific to this repository. If AGENTS.md already exists, update it and keep what is still correct.\n\n" +
				"Focus: $ARGUMENTS",
		},
		{
			Name:        "schedule",
			Description: "Create a scheduled task from a description",
			Source:      "builtin",
			Hint:        "<what to run and when>",
			Template: "Set up a scheduled task from this request: $ARGUMENTS\n\n" +
				"Work out what should run and how often. Restate the schedule and the prompt in plain words, " +
				"then create the task with the scheduling tool. If the timing or the action is unclear, ask one short question first.",
		},
	}
}

// Parse reads a command file. Front matter is optional; without it the whole text is the template.
func Parse(name string, data []byte) (Entry, error) {
	e := Entry{Name: name, Source: "file"}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		e.Template = text
		return e, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return Entry{}, errors.New("unterminated YAML front matter")
	}
	var meta map[string]any
	dec := yaml.NewDecoder(bytes.NewReader([]byte(strings.Join(lines[1:end], "\n"))))
	if err := dec.Decode(&meta); err != nil && !errors.Is(err, io.EOF) {
		return Entry{}, fmt.Errorf("invalid YAML front matter: %v", err)
	}
	e.Description = scalar(meta["description"])
	e.Agent = scalar(meta["agent"])
	e.Model = scalar(meta["model"])
	if b, ok := meta["subagent"].(bool); ok {
		e.Subagent = &b
	}
	e.Template = strings.Join(lines[end+1:], "\n")
	return e, nil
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

// LoadDir loads every *.md file of dir. A missing dir yields nothing. Bad files become warnings.
// Entries are sorted by name and warnings by path.
func LoadDir(dir string) ([]Entry, []Warning) {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, nil
	}
	sort.Strings(files)
	var out []Entry
	var warns []Warning
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			warns = append(warns, Warning{Path: f, Message: err.Error()})
			continue
		}
		e, err := Parse(strings.TrimSuffix(filepath.Base(f), ".md"), data)
		if err != nil {
			warns = append(warns, Warning{Path: f, Message: err.Error()})
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, warns
}

// Merge combines layers given lowest precedence first. The later layer wins per name; the result is sorted by name.
func Merge(layers ...[]Entry) []Entry {
	byName := map[string]Entry{}
	for _, l := range layers {
		for _, e := range l {
			byName[e.Name] = e
		}
	}
	out := make([]Entry, 0, len(byName))
	for _, e := range byName {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

const placeholder = "$ARGUMENTS"

// Expand replaces every $ARGUMENTS in one pass. Without a placeholder, non-empty args are appended after a blank line.
func Expand(template, args string) string {
	if strings.Contains(template, placeholder) {
		return strings.ReplaceAll(template, placeholder, args)
	}
	if args == "" {
		return template
	}
	return template + "\n\n" + args
}

// FilterPrefix returns the entries whose name starts with prefix, in their original order.
func FilterPrefix(entries []Entry, prefix string) []Entry {
	out := []Entry{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name, prefix) {
			out = append(out, e)
		}
	}
	return out
}
