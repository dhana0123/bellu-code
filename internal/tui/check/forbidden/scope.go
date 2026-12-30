package forbidden

import (
	"path"
	"strings"
)

// DefaultScope is the TUI_Scope: slash-separated globs relative to the
// repository root. "**" matches zero or more path segments.
var DefaultScope = []string{
	"internal/tui/**",
	"cmd/bellu/tui*.go",
	"tools/tuicheck/**",
	"testdata/tui/**",
	"docs/tui/**",
	"Makefile",
	".github/workflows/*",
	".goreleaser*.yml",
	".goreleaser*.yaml",
	"web/packages/ui/src/brand/themes/bellu.json",
	"go.mod",
}

func splitSegs(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// InScope reports whether the slash-separated relative file path matches any glob.
func InScope(globs []string, rel string) bool {
	segs := splitSegs(rel)
	for _, g := range globs {
		if matchSegs(splitSegs(g), segs) {
			return true
		}
	}
	return false
}

func matchSegs(g, p []string) bool {
	for len(g) > 0 {
		if g[0] == "**" {
			if len(g) == 1 {
				return true
			}
			for i := 0; i <= len(p); i++ {
				if matchSegs(g[1:], p[i:]) {
					return true
				}
			}
			return false
		}
		if len(p) == 0 {
			return false
		}
		if ok, err := path.Match(g[0], p[0]); err != nil || !ok {
			return false
		}
		g, p = g[1:], p[1:]
	}
	return len(p) == 0
}

// dirMayContain reports whether a directory can contain a file matched by any glob.
func dirMayContain(globs []string, rel string) bool {
	d := splitSegs(rel)
	for _, g := range globs {
		if dirMatches(splitSegs(g), d) {
			return true
		}
	}
	return false
}

func dirMatches(g, d []string) bool {
	for i, ds := range d {
		if i >= len(g)-0 {
			return false
		}
		if g[i] == "**" {
			return true
		}
		if i == len(g)-1 { // last glob segment names a file, not a directory
			return false
		}
		if ok, err := path.Match(g[i], ds); err != nil || !ok {
			return false
		}
	}
	return len(g) > len(d)
}

var vendorDirs = map[string]bool{"vendor": true, "node_modules": true, "third_party": true}

var licenseBases = []string{"license", "licence", "notice", "copying", "copyright", "third_party_notices", "third-party-notices", "authors", "patents"}

// skipFile reports whether the file is excluded from the scan: go.sum, and
// third-party license notices inside vendored directories.
func skipFile(rel string) bool {
	segs := splitSegs(rel)
	if len(segs) == 0 {
		return false
	}
	base := strings.ToLower(segs[len(segs)-1])
	if base == "go.sum" {
		return true
	}
	vendored := false
	for _, s := range segs[:len(segs)-1] {
		if vendorDirs[strings.ToLower(s)] {
			vendored = true
		}
	}
	if !vendored {
		return false
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	for _, l := range licenseBases {
		if stem == l || strings.HasPrefix(stem, l+"-") || strings.HasPrefix(stem, l+".") || strings.HasPrefix(stem, l+"_") {
			return true
		}
	}
	return false
}
