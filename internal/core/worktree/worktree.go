// Package worktree manages the git worktrees of a project: extra working
// folders, each on its own branch, that sessions can work in without
// touching the folder the user has checked out. Git runs as a separate
// program with explicit arguments, never through a shell.
package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dhana0123/bellu-code/internal/proc"
)

var (
	// ErrNotRepo means the project folder is not inside a git work tree.
	ErrNotRepo = errors.New("worktree: the project is not a git repository")
	// ErrBranchInUse means the branch is checked out in another work tree.
	ErrBranchInUse = errors.New("worktree: the branch is already checked out")
	// ErrDirty means the worktree has uncommitted changes.
	ErrDirty = errors.New("worktree: the worktree has uncommitted changes")
	// ErrNotFound means the folder is not a worktree of the project.
	ErrNotFound = errors.New("worktree: no such worktree")
	// ErrInvalidBranch means the branch name is not usable.
	ErrInvalidBranch = errors.New("worktree: invalid branch name")
	// ErrMainDirty means the project folder has uncommitted changes, so a
	// merge into it is refused.
	ErrMainDirty = errors.New("worktree: the project folder has uncommitted changes")
)

// Worktree describes one worktree.
type Worktree struct {
	Directory string `json:"directory"`
	Branch    string `json:"branch"`
	Head      string `json:"head,omitempty"`
}

// Manager manages the worktrees of the repository at Root. New worktrees
// go under Dir, one folder per branch.
type Manager struct {
	// Root is the project folder (the main work tree).
	Root string
	// Dir holds the worktree folders: <data>/worktree/<project id>.
	Dir string
	// Git is the git program; empty looks it up on PATH.
	Git string
}

func (m *Manager) git(ctx context.Context, dir string, args ...string) (string, error) {
	bin := m.Git
	if bin == "" {
		var err error
		if bin, err = exec.LookPath("git"); err != nil {
			return "", ErrNotRepo
		}
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	proc.Hide(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.String(), nil
}

// main returns the top folder of the main work tree.
func (m *Manager) main(ctx context.Context) (string, error) {
	out, err := m.git(ctx, m.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", ErrNotRepo
	}
	common := filepath.Clean(strings.TrimSpace(out))
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), nil
	}
	top, err := m.git(ctx, m.Root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ErrNotRepo
	}
	return filepath.Clean(strings.TrimSpace(top)), nil
}

type entry struct {
	dir, branch, head string
}

// entries lists every work tree git knows, the main one first.
func (m *Manager) entries(ctx context.Context) ([]entry, error) {
	out, err := m.git(ctx, m.Root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, ErrNotRepo
	}
	var list []entry
	var cur *entry
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			list = append(list, entry{dir: filepath.Clean(strings.TrimPrefix(line, "worktree "))})
			cur = &list[len(list)-1]
		case cur != nil && strings.HasPrefix(line, "branch "):
			cur.branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case cur != nil && strings.HasPrefix(line, "HEAD "):
			cur.head = strings.TrimPrefix(line, "HEAD ")
		}
	}
	return list, nil
}

// List returns the worktrees of the project, without the main work tree.
func (m *Manager) List(ctx context.Context) ([]Worktree, error) {
	all, err := m.entries(ctx)
	if err != nil {
		return nil, err
	}
	out := []Worktree{}
	for i, e := range all {
		if i == 0 {
			continue
		}
		out = append(out, Worktree{Directory: e.dir, Branch: e.branch, Head: e.head})
	}
	return out, nil
}

// Get returns the worktree at dir.
func (m *Manager) Get(ctx context.Context, dir string) (Worktree, error) {
	list, err := m.List(ctx)
	if err != nil {
		return Worktree{}, err
	}
	dir = filepath.Clean(dir)
	for _, w := range list {
		if w.Directory == dir {
			return w, nil
		}
	}
	return Worktree{}, ErrNotFound
}

var badBranch = regexp.MustCompile(`[\s~^:?*\[\\]|\.\.|@\{|//|^[-/.]|[/.]$|\.lock$`)

// slug turns a branch name into a folder name.
func slug(branch string) string {
	var b strings.Builder
	for _, r := range branch {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

// Create adds a worktree on branch under Dir. A new branch starts at the
// commit the project folder has checked out; an existing branch is checked
// out as it is. A branch checked out in another work tree, the project
// folder included, is refused.
func (m *Manager) Create(ctx context.Context, branch string) (Worktree, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" || len(branch) > 200 || badBranch.MatchString(branch) || slug(branch) == "" {
		return Worktree{}, ErrInvalidBranch
	}
	all, err := m.entries(ctx)
	if err != nil {
		return Worktree{}, err
	}
	for _, e := range all {
		if e.branch == branch {
			return Worktree{}, fmt.Errorf("%w: %s is checked out in %s", ErrBranchInUse, branch, e.dir)
		}
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return Worktree{}, err
	}
	dir := filepath.Join(m.Dir, slug(branch))
	for n := 2; ; n++ {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			break
		}
		dir = filepath.Join(m.Dir, fmt.Sprintf("%s-%d", slug(branch), n))
	}
	_, exists := m.git(ctx, m.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	args := []string{"worktree", "add", dir, branch}
	if exists != nil {
		args = []string{"worktree", "add", "-b", branch, dir, "HEAD"}
	}
	if _, err := m.git(ctx, m.Root, args...); err != nil {
		return Worktree{}, err
	}
	return m.Get(ctx, dir)
}

// Dirty reports whether the worktree at dir has uncommitted changes,
// untracked files included.
func (m *Manager) Dirty(ctx context.Context, dir string) (bool, error) {
	out, err := m.git(ctx, dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// Remove deletes the worktree at dir and its folder. A worktree with
// uncommitted changes is refused unless force is set. The branch is kept.
func (m *Manager) Remove(ctx context.Context, dir string, force bool) error {
	w, err := m.Get(ctx, dir)
	if err != nil {
		return err
	}
	if !force {
		dirty, err := m.Dirty(ctx, w.Directory)
		if err != nil {
			return err
		}
		if dirty {
			return ErrDirty
		}
	}
	args := []string{"worktree", "remove", w.Directory}
	if force {
		args = []string{"worktree", "remove", "--force", w.Directory}
	}
	_, err = m.git(ctx, m.Root, args...)
	return err
}

// Finish ends the work in the worktree at dir. With merge, the worktree's
// branch is merged into the branch the project folder has checked out,
// which must be clean; a worktree with uncommitted changes is refused. With
// merge off, the changes are discarded and the branch is deleted. Either
// way the worktree is removed afterwards.
func (m *Manager) Finish(ctx context.Context, dir string, merge bool) error {
	w, err := m.Get(ctx, dir)
	if err != nil {
		return err
	}
	if !merge {
		if err := m.Remove(ctx, w.Directory, true); err != nil {
			return err
		}
		if w.Branch != "" {
			_, err = m.git(ctx, m.Root, "branch", "-D", w.Branch)
		}
		return err
	}
	if dirty, err := m.Dirty(ctx, w.Directory); err != nil {
		return err
	} else if dirty {
		return ErrDirty
	}
	top, err := m.main(ctx)
	if err != nil {
		return err
	}
	if dirty, err := m.Dirty(ctx, top); err != nil {
		return err
	} else if dirty {
		return ErrMainDirty
	}
	if w.Branch == "" {
		return fmt.Errorf("worktree: %s has no branch to merge", w.Directory)
	}
	if _, err := m.git(ctx, top, "merge", "--no-edit", w.Branch); err != nil {
		_, _ = m.git(ctx, top, "merge", "--abort")
		return err
	}
	return m.Remove(ctx, w.Directory, false)
}
