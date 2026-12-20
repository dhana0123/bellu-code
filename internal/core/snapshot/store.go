// Package snapshot records the state of a project's work tree at the start
// and end of every agent step, so file changes can be shown and undone.
//
// Snapshots live in a separate ("shadow") git repository under the app data
// folder. It only reads the work tree; the user's own repository, its refs,
// index and history are never written (see git.go).
package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ID is a git tree hash in the shadow repository.
type ID string

// FileChange is one changed file between two snapshots.
type FileChange struct {
	Path      string `json:"path"`   // slash separated, relative to the project root
	Status    string `json:"status"` // added, modified, deleted
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"` // unified diff, 3 lines of context; omitted for binary
	Binary    bool   `json:"binary,omitempty"`
	// Outside marks a file outside the session folder. Snapshots do not cover
	// it, so Path is absolute and the patch is built from the edit or write
	// calls that changed it.
	Outside bool `json:"outside,omitempty"`
}

// Mode says whether snapshots are recorded.
type Mode string

const (
	ModeGit      Mode = "git"      // the project is a git work tree
	ModeDisabled Mode = "disabled" // off, no git binary, or not a git work tree
)

const (
	// MaxUntrackedBytes: new files above 2 MiB are not recorded.
	MaxUntrackedBytes = 2 << 20
	// PackCheck is the shortest time between two pack checks.
	PackCheck        = 10 * time.Minute
	PackLooseObjects = 2048
	PackMaxPacks     = 16
)

// Options configure a Store.
type Options struct {
	// DataDir holds the shadow repository of one project work tree, e.g.
	// <data>/snapshot/<project_id>/<hash of the work tree path>.
	DataDir string
	// Root is the project work tree.
	Root string
	// Git is the git binary; "" looks it up in PATH.
	Git string
	// Enabled is snapshot.enabled (default true).
	Enabled bool
}

// Store records and restores snapshots of one work tree. A disabled store
// is a no-op: Capture returns "" and the other methods do nothing.
type Store struct {
	mode     Mode
	g        *git
	userGit  string // the user's .git directory, read for info/exclude
	mu       sync.Mutex
	lastPack time.Time
}

// Disabled returns a no-op store.
func Disabled() *Store { return &Store{mode: ModeDisabled} }

// Open prepares the shadow repository of o.Root. It returns a disabled store
// (and no error) when snapshots are off, git is missing or Root is not a git
// work tree.
func Open(ctx context.Context, o Options) (*Store, error) {
	if !o.Enabled || o.Root == "" || o.DataDir == "" {
		return Disabled(), nil
	}
	root, err := filepath.EvalSymlinks(o.Root)
	if err != nil {
		return Disabled(), nil
	}
	userGit, ok := userGitDir(root)
	if !ok {
		return Disabled(), nil
	}
	bin := o.Git
	if bin == "" {
		if bin, err = exec.LookPath("git"); err != nil {
			return Disabled(), nil
		}
	}
	dataDir, err := filepath.Abs(o.DataDir)
	if err != nil {
		return nil, err
	}
	g, err := newGit(bin, dataDir, root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(g.gitDir, "HEAD")); err != nil {
		if _, err := g.run(ctx, nil, "init", "--quiet"); err != nil {
			return nil, err
		}
	}
	return &Store{mode: ModeGit, g: g, userGit: userGit}, nil
}

// userGitDir finds the .git directory of a work tree: a folder, or a file
// "gitdir: <path>" for linked work trees.
func userGitDir(root string) (string, bool) {
	p := filepath.Join(root, ".git")
	st, err := os.Stat(p)
	if err != nil {
		return "", false
	}
	if st.IsDir() {
		return p, true
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return "", false
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return dir, true
}

// Mode reports whether snapshots are recorded.
func (s *Store) Mode() Mode {
	if s == nil {
		return ModeDisabled
	}
	return s.mode
}

func (s *Store) on() bool { return s != nil && s.mode == ModeGit }

// excludePattern escapes a path for a gitignore file, anchored at the root.
func excludePattern(path string) string {
	r := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "!", `\!`, "#", `\#`)
	return "/" + r.Replace(path)
}

// syncExcludes writes the shadow repository's exclude file: the user's
// info/exclude (read only) plus new files above MaxUntrackedBytes.
func (s *Store) syncExcludes(ctx context.Context) error {
	var buf bytes.Buffer
	if b, err := os.ReadFile(filepath.Join(s.userGit, "info", "exclude")); err == nil {
		buf.Write(b)
		buf.WriteByte('\n')
	}
	out, err := s.g.run(ctx, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" {
			continue
		}
		if st, err := os.Lstat(filepath.Join(s.g.root, filepath.FromSlash(p))); err == nil && st.Mode().IsRegular() && st.Size() > MaxUntrackedBytes {
			buf.WriteString(excludePattern(p))
			buf.WriteByte('\n')
		}
	}
	dir := filepath.Join(s.g.gitDir, "info")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "exclude"), buf.Bytes(), 0o600)
}

// Capture records the work tree and returns its tree id. It returns "" for a
// disabled store.
func (s *Store) Capture(ctx context.Context) (ID, error) {
	if !s.on() {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.syncExcludes(ctx); err != nil {
		return "", err
	}
	if _, err := s.g.run(ctx, nil, "add", "--all", "--ignore-errors", "--", "."); err != nil {
		return "", err
	}
	out, err := s.g.run(ctx, nil, "write-tree")
	if err != nil {
		return "", err
	}
	return ID(strings.TrimSpace(string(out))), nil
}

// Changed lists the paths that differ between two snapshots, sorted.
func (s *Store) Changed(ctx context.Context, from, to ID) ([]string, error) {
	if !s.on() || from == "" || to == "" || from == to {
		return nil, nil
	}
	out, err := s.g.run(ctx, nil, "diff-tree", "-r", "--no-renames", "--name-only", "-z", string(from), string(to))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Diff describes the changes between two snapshots, limited to paths when
// given. withPatch adds a unified diff for each text file.
func (s *Store) Diff(ctx context.Context, from, to ID, paths []string, withPatch bool) ([]FileChange, error) {
	if !s.on() || from == "" || to == "" || from == to {
		return []FileChange{}, nil
	}
	args := func(extra ...string) []string {
		a := append([]string{"diff-tree", "-r", "--no-renames"}, extra...)
		a = append(a, string(from), string(to), "--")
		return append(a, paths...)
	}
	statusOut, err := s.g.run(ctx, nil, args("--name-status", "-z")...)
	if err != nil {
		return nil, err
	}
	byPath := map[string]*FileChange{}
	var order []string
	f := strings.Split(string(statusOut), "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		st, p := f[i], f[i+1]
		if st == "" || p == "" {
			continue
		}
		fc := &FileChange{Path: p, Status: statusName(st)}
		byPath[p] = fc
		order = append(order, p)
	}
	numOut, err := s.g.run(ctx, nil, args("--numstat", "-z")...)
	if err != nil {
		return nil, err
	}
	for _, rec := range strings.Split(string(numOut), "\x00") {
		cols := strings.SplitN(rec, "\t", 3)
		if len(cols) != 3 {
			continue
		}
		fc := byPath[cols[2]]
		if fc == nil {
			continue
		}
		if cols[0] == "-" {
			fc.Binary = true
			continue
		}
		fc.Additions, _ = strconv.Atoi(cols[0])
		fc.Deletions, _ = strconv.Atoi(cols[1])
	}
	out := make([]FileChange, 0, len(order))
	sort.Strings(order)
	for _, p := range order {
		fc := byPath[p]
		if withPatch && !fc.Binary {
			patch, err := s.g.run(ctx, nil, "diff-tree", "-r", "--no-renames", "-p", "-U3", "--no-color", string(from), string(to), "--", p)
			if err == nil {
				fc.Patch = string(patch)
			}
		}
		out = append(out, *fc)
	}
	return out, nil
}

func statusName(s string) string {
	switch s[:1] {
	case "A":
		return "added"
	case "D":
		return "deleted"
	}
	return "modified"
}

// Restore writes each path as it is in its snapshot; a path missing from its
// snapshot is deleted from the work tree.
func (s *Store) Restore(ctx context.Context, files map[string]ID) error {
	if !s.on() || len(files) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	byTree := map[ID][]string{}
	for p, id := range files {
		if id == "" {
			continue
		}
		if filepath.IsAbs(p) || !inside(filepath.Join(s.g.root, filepath.FromSlash(p)), s.g.root) {
			return fmt.Errorf("snapshot: path %q is outside the project", p)
		}
		byTree[id] = append(byTree[id], p)
	}
	for id, paths := range byTree {
		sort.Strings(paths)
		present := map[string]bool{}
		out, err := s.g.run(ctx, nil, append([]string{"ls-tree", "-r", "-z", "--name-only", string(id), "--"}, paths...)...)
		if err != nil {
			return err
		}
		for _, p := range strings.Split(string(out), "\x00") {
			if p != "" {
				present[p] = true
			}
		}
		var keep []string
		for _, p := range paths {
			if present[p] {
				keep = append(keep, p)
				continue
			}
			if err := os.Remove(filepath.Join(s.g.root, filepath.FromSlash(p))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if len(keep) > 0 {
			if _, err := s.g.run(ctx, nil, append([]string{"checkout", string(id), "--"}, keep...)...); err != nil {
				return err
			}
		}
	}
	return nil
}

// Pack merges every object into one pack when there are PackLooseObjects
// loose objects or PackMaxPacks packs, at most once per PackCheck. It never
// drops an object: snapshot trees have no refs, so pruning would lose them.
func (s *Store) Pack(ctx context.Context) error { return s.pack(ctx, false) }

// pack is Pack; force skips the interval and the limits.
func (s *Store) pack(ctx context.Context, force bool) error {
	if !s.on() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && !s.lastPack.IsZero() && time.Since(s.lastPack) < PackCheck {
		return nil
	}
	s.lastPack = time.Now()
	objects := filepath.Join(s.g.gitDir, "objects")
	loose := 0
	dirs, _ := os.ReadDir(objects)
	for _, d := range dirs {
		if d.IsDir() && len(d.Name()) == 2 {
			files, _ := os.ReadDir(filepath.Join(objects, d.Name()))
			loose += len(files)
		}
	}
	oldPacks, _ := filepath.Glob(filepath.Join(objects, "pack", "pack-*.pack"))
	if !force && loose < PackLooseObjects && len(oldPacks) < PackMaxPacks {
		return nil
	}
	list, err := s.g.run(ctx, nil, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(objects, "pack"), 0o700); err != nil {
		return err
	}
	out, err := s.g.run(ctx, list, "pack-objects", "-q", filepath.Join(objects, "pack", "pack"))
	if err != nil {
		return err
	}
	name := "pack-" + strings.TrimSpace(string(out))
	if _, err := os.Stat(filepath.Join(objects, "pack", name+".idx")); err != nil {
		return fmt.Errorf("snapshot: new pack index missing: %w", err)
	}
	for _, p := range oldPacks {
		base := strings.TrimSuffix(p, ".pack")
		if filepath.Base(base) == name {
			continue
		}
		for _, ext := range []string{".pack", ".idx", ".rev", ".keep"} {
			_ = os.Remove(base + ext)
		}
	}
	_, err = s.g.run(ctx, nil, "prune-packed", "-q")
	return err
}
