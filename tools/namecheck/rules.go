package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/legacyvalues"
)

// Check is an extra rule that runs after the core scan. It sees the same
// tracked file list and returns its own matches.
type Check func(root string, files []string) ([]Match, error)

// ExtraChecks run in the same Name_Check run as the core rules.
var ExtraChecks = []Check{
	CheckLegacyCodeGraph,
	CheckReferencePaths,
	CheckManifestNames,
	CheckPackageNames,
	CheckPackageURLs,
	CheckSingleGoMod,
	CheckDependencyReport,
}

// The strings below are assembled at run time so that this file does not
// itself contain the names it forbids.
var (
	legacyExempt = "internal/legacyvalues/legacyvalues.go"
	// referenceRepo is the absolute path of the Reference_Repo.
	referenceRepo = "/home/ubuntu/" + "bellucode"
	// referenceFolder is the Reference_Repo folder name.
	referenceFolder = "bellucode"
	forbiddenName   = "open" + "code"
)

// Manifest and lockfile base names whose dependency names are checked.
var manifestFiles = map[string]bool{
	"package.json": true, "pnpm-lock.yaml": true, "go.mod": true,
	"go.sum": true, "Cargo.toml": true, "Cargo.lock": true,
}

// Canonical metadata URLs (Requirement 2.6).
const (
	repositoryURL = "https://github.com/dhana0123/bellu-code"
	homepageURL   = "https://belluai.com"
	docsURL       = "https://docs.belluai.com"
	packagePrefix = "@bellucode/"
)

func without(files []string, skip string) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		if f != skip {
			out = append(out, f)
		}
	}
	return out
}

func base(rel string) string { return path.Base(rel) }

// isFixturePath reports whether rel has a testdata, fixtures or fixture
// directory segment. Package-name and go.mod rules do not apply there;
// those directories hold sample inputs, not real packages.
func isFixturePath(rel string) bool {
	segs := strings.Split(rel, "/")
	for _, s := range segs[:len(segs)-1] {
		switch s {
		case "testdata", "fixtures", "fixture":
			return true
		}
	}
	return false
}

// readText returns the file text, or ok=false when the file is missing,
// not a regular file or not UTF-8.
func readText(root, rel string) (string, bool) {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(abs)
	if err != nil || !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

// CheckLegacyCodeGraph reports the legacy code-graph name in every path and file
// except the single legacy-values module (Requirement 14.18).
func CheckLegacyCodeGraph(root string, files []string) ([]Match, error) {
	rep, err := Scan(root, without(files, legacyExempt),
		[]Rule{{Name: "legacy-code-graph", Pattern: legacyvalues.LegacyCodeGraphName}}, nil)
	return rep.Matches, err
}

var climbRe = regexp.MustCompile(`(?i)(?:\.\.[/\\])+` + referenceFolder + `(?:[/\\]|[^\w./\\-]|$)`)

// CheckReferencePaths reports absolute paths into the Reference_Repo,
// relative climbs into a sibling folder of that name, and symlinks that
// resolve into it (Requirements 1.5, 1.6).
func CheckReferencePaths(root string, files []string) ([]Match, error) {
	rep, err := Scan(root, files, []Rule{{Name: "reference-repo", Pattern: referenceRepo}}, nil)
	if err != nil {
		return nil, err
	}
	out := rep.Matches
	for _, rel := range files {
		if text, ok := readText(root, rel); ok {
			for i, line := range strings.Split(text, "\n") {
				for _, m := range climbRe.FindAllString(line, -1) {
					out = append(out, Match{Path: rel, Line: i + 1, Matched: trimClimb(m)})
				}
			}
		}
		if t, ok := symlinkIntoReference(root, rel); ok {
			out = append(out, Match{Path: rel, Matched: "symlink -> " + t})
		}
	}
	return out, nil
}

// trimClimb drops the one character the pattern consumes after the folder
// name when that character is not a path separator.
func trimClimb(m string) string {
	i := strings.LastIndex(strings.ToLower(m), referenceFolder) + len(referenceFolder)
	if i < len(m) && m[i] != '/' && m[i] != '\\' {
		return m[:i]
	}
	return m
}

func within(dir, p string) bool {
	r, err := filepath.Rel(dir, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// symlinkIntoReference reports the target of a tracked symlink that resolves
// inside the Reference_Repo or the sibling folder of that name.
func symlinkIntoReference(root, rel string) (string, bool) {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(abs)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	target, err := os.Readlink(abs)
	if err != nil {
		return "", false
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(abs), resolved)
	}
	resolved = filepath.Clean(resolved)
	if ev, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = ev
	}
	absRoot, _ := filepath.Abs(root)
	dirs := []string{referenceRepo, filepath.Join(filepath.Dir(absRoot), referenceFolder)}
	if ev, err := filepath.EvalSymlinks(dirs[1]); err == nil {
		dirs = append(dirs, ev)
	}
	for _, d := range dirs {
		if within(d, resolved) {
			return target, true
		}
	}
	return "", false
}

var nameTokenRe = regexp.MustCompile(`(?i)[A-Za-z0-9@_./:~^+-]*` + forbiddenName + `[A-Za-z0-9@_./:~^+-]*`)

// CheckManifestNames reports, in manifests and lockfiles, each dependency
// name that contains the forbidden name, with path, line and the whole name
// (Requirement 4.2).
func CheckManifestNames(root string, files []string) ([]Match, error) {
	var out []Match
	for _, rel := range files {
		if !manifestFiles[base(rel)] {
			continue
		}
		text, ok := readText(root, rel)
		if !ok {
			continue
		}
		for i, line := range strings.Split(text, "\n") {
			for _, tok := range nameTokenRe.FindAllString(line, -1) {
				out = append(out, Match{Path: rel, Line: i + 1, Matched: tok})
			}
		}
	}
	return out, nil
}

// lineOf returns the 1-based line of the first occurrence of key as a JSON
// key in text, or 1 when it is absent.
func lineOf(text, key string) int {
	idx := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `"\s*:`).FindStringIndex(text)
	if idx == nil {
		return 1
	}
	return strings.Count(text[:idx[0]], "\n") + 1
}

func packageJSONs(files []string) []string {
	var out []string
	for _, f := range files {
		if base(f) == "package.json" {
			out = append(out, f)
		}
	}
	return out
}

// CheckPackageNames requires every package.json name to start with
// "@bellucode/" (Requirement 2.4). Paths with a testdata, fixtures or
// fixture directory segment are exempt.
func CheckPackageNames(root string, files []string) ([]Match, error) {
	var out []Match
	for _, rel := range packageJSONs(files) {
		if isFixturePath(rel) {
			continue
		}
		text, ok := readText(root, rel)
		if !ok {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			out = append(out, Match{Path: rel, Line: 1, Matched: "invalid package.json: " + err.Error()})
			continue
		}
		var name string
		_ = json.Unmarshal(m["name"], &name)
		if !strings.HasPrefix(name, packagePrefix) {
			out = append(out, Match{Path: rel, Line: lineOf(text, "name"),
				Matched: fmt.Sprintf("package name %q must start with %s", name, packagePrefix)})
		}
	}
	return out, nil
}

func normURL(u string) string {
	u = strings.TrimSpace(u)
	u = strings.TrimPrefix(u, "git+")
	u = strings.TrimSuffix(u, "#readme")
	u = strings.TrimRight(u, "/")
	u = strings.TrimSuffix(u, ".git")
	return strings.TrimRight(u, "/")
}

// urlField decodes a manifest field that is a URL string or an object with
// a "url" member. present is false when the field is absent.
func urlField(raw json.RawMessage) (u string, present bool) {
	if len(raw) == 0 {
		return "", false
	}
	if json.Unmarshal(raw, &u) == nil {
		return u, true
	}
	var o struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.URL, true
}

// CheckPackageURLs checks the repository, homepage and docs URLs of
// package.json files (Requirement 2.6). A field that is present must hold
// the Bellu URL. The repository root manifest must carry repository and
// homepage.
func CheckPackageURLs(root string, files []string) ([]Match, error) {
	var out []Match
	fields := []struct {
		keys []string
		want string
		req  bool // required in the root manifest
	}{
		{[]string{"repository"}, repositoryURL, true},
		{[]string{"homepage"}, homepageURL, true},
		{[]string{"docs", "documentation"}, docsURL, false},
	}
	for _, rel := range packageJSONs(files) {
		text, ok := readText(root, rel)
		if !ok {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &m) != nil {
			continue // reported by CheckPackageNames
		}
		for _, f := range fields {
			found := false
			for _, k := range f.keys {
				u, present := urlField(m[k])
				if !present {
					continue
				}
				found = true
				if normURL(u) != f.want {
					out = append(out, Match{Path: rel, Line: lineOf(text, k),
						Matched: fmt.Sprintf("%s %q must be %s", k, u, f.want)})
				}
			}
			if !found && f.req && rel == "package.json" {
				out = append(out, Match{Path: rel, Line: 1,
					Matched: fmt.Sprintf("missing %s (must be %s)", f.keys[0], f.want)})
			}
		}
	}
	return out, nil
}

// CheckSingleGoMod requires exactly one go.mod among the tracked files
// (Requirement 2.5). go.mod files under a testdata, fixtures or fixture
// directory segment are not counted.
func CheckSingleGoMod(root string, files []string) ([]Match, error) {
	var mods []string
	for _, f := range files {
		if base(f) == "go.mod" && !isFixturePath(f) {
			mods = append(mods, f)
		}
	}
	sort.Strings(mods)
	switch {
	case len(mods) == 0:
		return []Match{{Path: "go.mod", Matched: "no go.mod found; exactly one is required"}}, nil
	case len(mods) == 1:
		return nil, nil
	}
	var out []Match
	for _, p := range mods {
		out = append(out, Match{Path: p, Matched: fmt.Sprintf("%d go.mod files found; exactly one is required", len(mods))})
	}
	return out, nil
}

// RunExtraChecks runs every extra check and returns the matches sorted by
// path then line.
func RunExtraChecks(root string, files []string, checks []Check) ([]Match, error) {
	var out []Match
	for _, c := range checks {
		ms, err := c(root, files)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}
