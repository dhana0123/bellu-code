package tool

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 23: Outside paths always ask.
//
// A path whose real location is outside the project root and paths.allowed is
// reported as outside, so the permission manager forces `ask`. The expected
// answer comes from a small model of the temp tree, not from Resolve.
//
// **Validates: Requirements 10.10**

type pathZone int

const (
	zoneRoot pathZone = iota
	zoneAllowed
	zoneOutside
)

// Layout under base:
//
//	root/sub/
//	root/link_out     -> ../outside
//	root/link_allowed -> ../allowed
//	root/link_in      -> sub
//	allowed/
//	outside/
//	outside/back      -> ../root/sub
func buildPathTree(t *testing.T) (base string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	b, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"root/sub", "allowed", "outside"} {
		if err := os.MkdirAll(filepath.Join(b, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"root/link_out":     "../outside",
		"root/link_allowed": "../allowed",
		"root/link_in":      "sub",
		"outside/back":      "../root/sub",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(b, name)); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// modelZone says where a path from root lands once `..` is applied lexically
// and symlinks are followed.
func modelZone(base, root, path string) pathZone {
	clean := filepath.Join(root, path)
	rel, err := filepath.Rel(base, clean)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return zoneOutside
	}
	comps := strings.Split(rel, string(filepath.Separator))
	zone, top := zoneOutside, false
	switch comps[0] {
	case "root":
		zone, top = zoneRoot, true
	case "allowed":
		zone = zoneAllowed
	case "outside":
		zone, top = zoneOutside, true
	}
	for _, c := range comps[1:] {
		switch {
		case zone == zoneRoot && top && c == "link_out":
			zone, top = zoneOutside, true
		case zone == zoneRoot && top && c == "link_allowed":
			zone, top = zoneAllowed, false
		case zone == zoneRoot && top && c == "link_in":
			top = false
		case zone == zoneOutside && top && c == "back":
			zone, top = zoneRoot, false
		default:
			top = false
		}
	}
	return zone
}

func TestOutsidePathsAlwaysAskProperty(t *testing.T) {
	base := buildPathTree(t)
	root := filepath.Join(base, "root")
	allowed := filepath.Join(base, "allowed")
	p, err := NewPaths(root, []string{allowed})
	if err != nil {
		t.Fatal(err)
	}
	segs := []string{"sub", "link_out", "link_allowed", "link_in", "back", "..", "..", "root", "outside", "allowed", "new", "file.txt"}

	rapid.Check(t, func(t *rapid.T) {
		parts := rapid.SliceOfN(rapid.SampledFrom(segs), 1, 8).Draw(t, "segments")
		rel := filepath.Join(parts...)

		abs, outside, err := p.Resolve(rel)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", rel, err)
		}
		want := modelZone(base, root, rel) == zoneOutside
		if outside != want {
			t.Fatalf("Resolve(%q) = %q, outside=%v, want %v", rel, abs, outside, want)
		}
		// The flag must agree with the resolved location itself.
		if outside && (within(root, abs) || within(allowed, abs)) {
			t.Fatalf("%q flagged outside but resolves inside to %q", rel, abs)
		}
		if !outside && !within(root, abs) && !within(allowed, abs) {
			t.Fatalf("%q not flagged outside but resolves to %q", rel, abs)
		}
	})
}

func TestOutsidePathsAbsoluteInputProperty(t *testing.T) {
	base := buildPathTree(t)
	root := filepath.Join(base, "root")
	p, err := NewPaths(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	segs := []string{"sub", "link_out", "link_allowed", "link_in", "new", "file.txt"}

	rapid.Check(t, func(t *rapid.T) {
		parts := rapid.SliceOfN(rapid.SampledFrom(segs), 1, 6).Draw(t, "segments")
		abs, outside, err := p.Resolve(filepath.Join(append([]string{root}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		// With no allowed folders, anything that passes through a link to a
		// sibling folder is outside; everything else is inside.
		want := modelZone(base, root, filepath.Join(parts...)) != zoneRoot
		if outside != want {
			t.Fatalf("%v: %q outside=%v, want %v", parts, abs, outside, want)
		}
	})
}
