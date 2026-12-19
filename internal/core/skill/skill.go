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
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Info is one loaded skill, as listed by GET /api/skill.
type Info struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	Source      string `json:"source"`
	Plugin      string `json:"plugin,omitempty" jsonschema:"Plugin that declared the skill folder, when source is plugin"`
	Enabled     bool   `json:"enabled"`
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

// Folder kinds, lowest precedence first.
const (
	SourceBuiltin = "builtin"
	SourceCache   = "cache"
	SourceGlobal  = "global"
	SourcePlugin  = "plugin"
	SourceProject = "project"
	SourceConfig  = "config"
)

// Folder is one skill folder tagged with its kind. A cache folder is one
// installed skill version directory (it holds SKILL.md itself); every other
// kind holds one subfolder per skill. A plugin folder that was rejected
// carries the reason in Reject and contributes no skills.
type Folder struct {
	Path   string
	Source string
	Plugin string
	Reject string
}

// FolderOpt adds optional folders to Folders.
type FolderOpt func(*folderOpts)

type folderOpts struct {
	builtins bool
	cacheDir string
	plugins  []pluginFolders
}

// WithBuiltins adds the skills that ship with Bellu Code, below every folder.
func WithBuiltins() FolderOpt {
	return func(o *folderOpts) { o.builtins = true }
}

type pluginFolders struct {
	name, workDir string
	paths         []string
}

// WithCache adds the newest installed version of every cached skill below cacheDir.
func WithCache(cacheDir string) FolderOpt {
	return func(o *folderOpts) { o.cacheDir = cacheDir }
}

// WithPlugin adds skill folders declared by a plugin. Relative paths resolve
// against workDir. A path that resolves outside workDir (absolute, "..", or
// through a symbolic link) is kept as a rejected folder naming the plugin.
func WithPlugin(name, workDir string, paths ...string) FolderOpt {
	return func(o *folderOpts) { o.plugins = append(o.plugins, pluginFolders{name, workDir, paths}) }
}

// compatDirs are the per-folder skill roots other agent tools use, read
// alongside Bellu's own .bellu/skills. Later entries win.
var compatDirs = []string{".claude", ".agents", ".bellucode"}

// Folders returns the tagged skill folders in precedence order (lowest first):
// built-in, cache, global (~/.claude/skills, ~/.agents/skills, then
// ~/.config/bellu/skills), plugin, project, then the configured extra folders.
// Project folders are read in projectDir and each of its parents (outermost
// first, the home folder excluded), each as .claude/skills, .agents/skills and
// .bellu/skills, so a folder nearer the project wins.
// Relative extra folders resolve against projectDir; a leading "~" is the home directory.
func Folders(home, projectDir string, extra []string, opts ...FolderOpt) []Folder {
	var o folderOpts
	for _, f := range opts {
		f(&o)
	}
	var out []Folder
	if o.builtins {
		out = append(out, Folder{Source: SourceBuiltin})
	}
	if o.cacheDir != "" {
		for _, p := range CachedFolders(o.cacheDir) {
			out = append(out, Folder{Path: p, Source: SourceCache})
		}
	}
	if home != "" {
		for _, d := range compatDirs {
			out = append(out, Folder{Path: filepath.Join(home, d, "skills"), Source: SourceGlobal})
		}
	}
	out = append(out, Folder{Path: filepath.Join(home, ".config", "bellu", "skills"), Source: SourceGlobal})
	for _, p := range o.plugins {
		for _, raw := range p.paths {
			if raw == "" {
				continue
			}
			f := Folder{Source: SourcePlugin, Plugin: p.name}
			abs, err := contained(p.workDir, raw)
			if err != nil {
				f.Path = raw
				f.Reject = err.Error()
			} else {
				f.Path = abs
			}
			out = append(out, f)
		}
	}
	for _, dir := range projectChain(home, projectDir) {
		for _, d := range compatDirs {
			out = append(out, Folder{Path: filepath.Join(dir, d, "skills"), Source: SourceProject})
		}
		out = append(out, Folder{Path: filepath.Join(dir, ".bellu", "skills"), Source: SourceProject})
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
		out = append(out, Folder{Path: filepath.Clean(e), Source: SourceConfig})
	}
	return out
}

// projectChain is projectDir and its parents, outermost first. The home
// folder and anything above it are left out: home's folders are the global ones.
func projectChain(home, projectDir string) []string {
	if projectDir == "" {
		return nil
	}
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		dir = projectDir
	}
	dir = filepath.Clean(dir)
	homeAbs := ""
	if home != "" {
		if h, err := filepath.Abs(home); err == nil {
			homeAbs = filepath.Clean(h)
		}
	}
	var chain []string
	for {
		if homeAbs != "" && within(dir, homeAbs) { // dir is home or above it

			break
		}
		chain = append(chain, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	if len(chain) == 0 {
		chain = []string{filepath.Clean(projectDir)}
	}
	return chain
}

// contained resolves raw against workDir and returns the cleaned absolute path
// when its symlink-resolved form lies inside the symlink-resolved workDir.
func contained(workDir, raw string) (string, error) {
	if workDir == "" {
		return "", errors.New("plugin has no working directory")
	}
	root, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	p := raw
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	p = filepath.Clean(p)
	realRoot := resolveExisting(root)
	if !within(realRoot, resolveExisting(p)) {
		return "", fmt.Errorf("folder %q resolves outside the plugin working directory", raw)
	}
	return p, nil
}

// resolveExisting evaluates symlinks of the longest existing prefix of p and
// appends the missing remainder.
func resolveExisting(p string) string {
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// CachedFolders returns the newest installed version directory of each skill
// name below cacheDir (cacheDir/<name>/<version>), sorted by name.
func CachedFolders(cacheDir string) []string {
	names, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range names {
		if !n.IsDir() || strings.HasPrefix(n.Name(), ".") {
			continue
		}
		vers, err := os.ReadDir(filepath.Join(cacheDir, n.Name()))
		if err != nil {
			continue
		}
		best := ""
		for _, v := range vers {
			if !v.IsDir() || strings.HasPrefix(v.Name(), ".") {
				continue
			}
			if best == "" || versionLess(best, v.Name()) {
				best = v.Name()
			}
		}
		if best != "" {
			out = append(out, filepath.Join(cacheDir, n.Name(), best))
		}
	}
	return out
}

// versionLess compares dotted versions numerically per segment, falling back
// to string comparison for non-numeric segments.
func versionLess(a, b string) bool {
	as, bs := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, ex := strconv.Atoi(as[i])
		y, ey := strconv.Atoi(bs[i])
		if ex == nil && ey == nil {
			if x != y {
				return x < y
			}
			continue
		}
		if as[i] != bs[i] {
			return as[i] < bs[i]
		}
	}
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	return a < b
}

// Filter marks each skill Enabled unless its name is in disabled.
func Filter(res Result, disabled []string) Result {
	off := make(map[string]bool, len(disabled))
	for _, d := range disabled {
		off[d] = true
	}
	out := Result{Skills: make([]Info, len(res.Skills)), Warnings: res.Warnings}
	for i, s := range res.Skills {
		s.Enabled = !off[s.Name]
		out.Skills[i] = s
	}
	return out
}

// SetEnabled returns the disabled set with name turned on or off. Enabling
// removes the name; disabling adds it when absent. The input is not modified,
// and the result keeps the order of the input with new names appended.
func SetEnabled(disabled []string, name string, on bool) []string {
	out := make([]string, 0, len(disabled)+1)
	found := false
	for _, d := range disabled {
		if d == name {
			if on || found {
				continue
			}
			found = true
		}
		out = append(out, d)
	}
	if !on && !found {
		out = append(out, name)
	}
	return out
}

// Enabled returns the skills of res that are not disabled, as Filter marks them.
func Enabled(res Result, disabled []string) []Info {
	var out []Info
	for _, s := range Filter(res, disabled).Skills {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out
}

// parseLoose reads a skill file like Parse, but a missing name falls back to
// the file's id (the folder of a SKILL.md, or the base name of a loose
// <name>.md in root), and a missing description or front matter is allowed.
func parseLoose(data []byte, file, root string) (name, description, body string, err error) {
	id := filepath.Base(filepath.Dir(file))
	if filepath.Base(file) != "SKILL.md" && filepath.Dir(file) == filepath.Clean(root) {
		id = strings.TrimSuffix(filepath.Base(file), ".md")
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	if strings.TrimRight(strings.SplitN(text, "\n", 2)[0], " \t") != "---" {
		return id, "", text, nil
	}
	name, description, body, err = Parse(data)
	if err == nil {
		return name, description, body, nil
	}
	msg := err.Error()
	if msg != "missing name" && msg != "missing description" && msg != "missing name and description" {
		return "", "", "", err
	}
	// Re-read the parts Parse rejected; the front matter itself is valid.
	lines := strings.Split(text, "\n")
	end := 1
	for ; end < len(lines) && strings.TrimRight(lines[end], " \t") != "---"; end++ {
	}
	var meta map[string]any
	_ = yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &meta)
	name, description = scalar(meta["name"]), scalar(meta["description"])
	if name == "" {
		name = id
	}
	if end+1 <= len(lines) {
		body = strings.Join(lines[end+1:], "\n")
	}
	return name, description, body, nil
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

// maxScanDepth bounds how deep below a skill folder SKILL.md files are looked for.
const maxScanDepth = 6

// scanFolder lists the skill files below root: every SKILL.md up to
// maxScanDepth folders down (a folder holding one is not searched further),
// plus loose <name>.md files directly in root. Hidden entries and
// node_modules are skipped. The result is sorted.
func scanFolder(root string) ([]string, error) {
	type item struct {
		dir   string
		depth int
	}
	var files []string
	queue := []item{{root, 0}}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(it.dir)
		if err != nil {
			if it.depth == 0 {
				return nil, err
			}
			continue
		}
		var subdirs []string
		var loose []string
		found := false
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			full := filepath.Join(it.dir, name)
			st, err := os.Stat(full) // follows symbolic links
			if err != nil {
				continue
			}
			switch {
			case st.IsDir():
				subdirs = append(subdirs, full)
			case name == "SKILL.md":
				found = true
			case it.depth == 0 && strings.HasSuffix(name, ".md"):
				loose = append(loose, full)
			}
		}
		if found {
			files = append(files, filepath.Join(it.dir, "SKILL.md"))
			continue
		}
		files = append(files, loose...)
		if it.depth < maxScanDepth {
			for _, d := range subdirs {
				queue = append(queue, item{d, it.depth + 1})
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// Discover loads skills from the given tagged folders (lowest precedence first).
// A folder holds skills as SKILL.md files in subfolders (up to six levels
// down) or as loose <name>.md files; a built-in folder holds the skills that
// ship with Bellu Code. A skill in a
// later folder replaces one with the same name from an earlier folder. Missing
// folders are ignored. Unreadable or invalid files become warnings and never stop
// other skills from loading. Skills are sorted by name, warnings by path.
func Discover(folders []Folder) Result {
	byName := map[string]Info{}
	res := Result{Skills: []Info{}, Warnings: []Warning{}}
	for _, fo := range folders {
		folder := fo.Path
		if fo.Reject != "" {
			res.Warnings = append(res.Warnings, Warning{Path: folder, Message: fmt.Sprintf("plugin %q: %s", fo.Plugin, fo.Reject)})
			continue
		}
		if fo.Source == SourceBuiltin {
			for _, b := range builtinSkills() {
				byName[b.Name] = b
			}
			continue
		}
		var files []string
		if fo.Source == SourceCache {
			file := filepath.Join(folder, "SKILL.md")
			if st, err := os.Stat(file); err == nil && !st.IsDir() {
				files = []string{file}
			}
		} else {
			if st, err := os.Stat(folder); err != nil || !st.IsDir() {
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					res.Warnings = append(res.Warnings, Warning{Path: folder, Message: err.Error()})
				}
				continue
			}
			found, err := scanFolder(folder)
			if err != nil {
				res.Warnings = append(res.Warnings, Warning{Path: folder, Message: err.Error()})
				continue
			}
			files = found
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				res.Warnings = append(res.Warnings, Warning{Path: file, Message: err.Error()})
				continue
			}
			name, desc, body, err := parseLoose(data, file, folder)
			if err != nil {
				res.Warnings = append(res.Warnings, Warning{Path: file, Message: err.Error()})
				continue
			}
			byName[name] = Info{Name: name, Description: desc, Path: file, Content: body, Source: fo.Source, Plugin: fo.Plugin, Enabled: true}
		}
	}
	for _, s := range byName {
		res.Skills = append(res.Skills, s)
	}
	sort.Slice(res.Skills, func(i, j int) bool { return res.Skills[i].Name < res.Skills[j].Name })
	sort.Slice(res.Warnings, func(i, j int) bool { return res.Warnings[i].Path < res.Warnings[j].Path })
	return res
}

// CheckFile reports why data could not be loaded as a skill file, or nil when
// it can. It applies the same rules as Discover.
func CheckFile(data []byte) error {
	_, _, _, err := parseLoose(data, filepath.Join("x", "SKILL.md"), "")
	return err
}

// Editable reports whether a skill's file may be changed from the app: skills
// in the user's own folders can, built-in, installed and plugin skills cannot.
func Editable(s Info) bool {
	switch s.Source {
	case SourceGlobal, SourceProject, SourceConfig:
		return true
	}
	return false
}
