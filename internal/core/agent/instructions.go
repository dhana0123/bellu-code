package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// InstructionFile is one project or global instruction file.
type InstructionFile struct {
	Path    string // absolute path
	Content string
}

// InstructionOptions says where instructions are looked up.
type InstructionOptions struct {
	// Start is the working directory of the session; Root is the project root.
	Start, Root string
	// Home is the user's home directory; GlobalDir is the global config
	// folder (holding a global AGENTS.md). Either may be empty.
	Home, GlobalDir string
	// Configured is the `instructions` list of the config: absolute paths,
	// paths starting with "~/", or glob patterns searched upward from Start
	// to Root.
	Configured []string
	// NoProject and NoGlobal switch off AGENTS.md discovery.
	NoProject, NoGlobal bool
}

// InstructionsFileName is the file looked up in every directory.
const InstructionsFileName = "AGENTS.md"

// DiscoverInstructions returns the instruction files in render order:
//
//  1. the global AGENTS.md,
//  2. AGENTS.md of the directories from Start up to Root, nearest first
//     (the walk stops at Home when Start is inside Home but outside Root),
//  3. files named by Configured, in list order, each pattern's matches sorted.
//
// A path appears once. If a path is found again later, the first position is
// kept and the content of the later read replaces the earlier one. Missing
// and unreadable files are skipped. Remote (http, https) entries are ignored.
func DiscoverInstructions(o InstructionOptions) ([]InstructionFile, error) {
	var order []string
	content := map[string]string{}
	add := func(p string) {
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		if _, ok := content[p]; !ok {
			order = append(order, p)
		}
		content[p] = string(b)
	}

	start := clean(o.Start)
	root := clean(o.Root)
	home := clean(o.Home)
	var globalFile string
	if o.GlobalDir != "" {
		globalFile = filepath.Join(clean(o.GlobalDir), InstructionsFileName)
	}

	if !o.NoGlobal && globalFile != "" {
		add(globalFile)
	}
	if !o.NoProject && start != "" && root != "" && within(root, start) {
		for _, dir := range ancestors(start, root) {
			p := filepath.Join(dir, InstructionsFileName)
			if o.NoGlobal && p == globalFile {
				continue
			}
			add(p)
		}
	}
	for _, src := range o.Configured {
		if src == "" || strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
			continue
		}
		for _, p := range matchConfigured(src, start, root, home, clean(o.GlobalDir), !o.NoProject) {
			add(p)
		}
	}

	out := make([]InstructionFile, 0, len(order))
	for _, p := range order {
		out = append(out, InstructionFile{Path: p, Content: content[p]})
	}
	return out, nil
}

func clean(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// within reports whether p is root or below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// ancestors lists start, its parent, and so on up to and including root.
func ancestors(start, root string) []string {
	var out []string
	for dir := start; ; dir = filepath.Dir(dir) {
		out = append(out, dir)
		if dir == root || filepath.Dir(dir) == dir {
			return out
		}
	}
}

func matchConfigured(src, start, root, home, globalDir string, project bool) []string {
	if src == "~" || strings.HasPrefix(src, "~/") {
		if home == "" {
			return nil
		}
		src = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(src, "~"), "/"))
	}
	if filepath.IsAbs(src) {
		return globFiles(src)
	}
	// Relative: search upward from start to root, nearest directory first.
	if project && start != "" && root != "" && within(root, start) {
		var out []string
		for _, dir := range ancestors(start, root) {
			out = append(out, globFiles(filepath.Join(dir, src))...)
		}
		return out
	}
	if globalDir != "" {
		return globFiles(filepath.Join(globalDir, src))
	}
	return nil
}

// globFiles expands a pattern (or a literal path) to regular files, sorted.
func globFiles(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, m)
	}
	return out
}
