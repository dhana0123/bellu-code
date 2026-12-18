package tool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Paths resolves tool paths against the project root and the extra folders
// allowed by paths.allowed in the config.
type Paths struct {
	root    string
	allowed []string
	// readable are folders only the read tool may open without asking, such
	// as the folder of saved tool output.
	readable []string
}

// AddReadable lets the read tool open files under dir without a permission
// ask. Write tools still treat dir as outside the project. Call it before
// the tools run.
func (p *Paths) AddReadable(dir string) error {
	r, err := Resolve(p.root, dir)
	if err != nil {
		return err
	}
	p.readable = append(p.readable, r)
	return nil
}

// Readable reports whether an already resolved path lies in a folder added
// with AddReadable.
func (p *Paths) Readable(abs string) bool {
	for _, d := range p.readable {
		if within(d, abs) {
			return true
		}
	}
	return false
}

// NewPaths builds a Paths for a project root. Root and allowed entries are
// made absolute and have symbolic links resolved.
func NewPaths(root string, allowed []string) (*Paths, error) {
	r, err := Resolve(root, root)
	if err != nil {
		return nil, err
	}
	p := &Paths{root: r}
	for _, a := range allowed {
		if a == "" {
			continue
		}
		ra, err := Resolve(r, a)
		if err != nil {
			return nil, err
		}
		p.allowed = append(p.allowed, ra)
	}
	return p, nil
}

// In returns path rules for another root, such as a git worktree of the
// project, with the same allowed and readable folders.
func (p *Paths) In(root string) (*Paths, error) {
	r, err := Resolve(root, root)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(r); err != nil || !info.IsDir() {
		return nil, errors.New("folder does not exist: " + root)
	}
	return &Paths{root: r, allowed: append([]string(nil), p.allowed...), readable: append([]string(nil), p.readable...)}, nil
}

// Root returns the resolved project root.
func (p *Paths) Root() string { return p.root }

// Resolve returns the absolute, symlink-free form of path (relative paths are
// taken from the project root) and whether it lies outside the project root
// and every allowed folder.
func (p *Paths) Resolve(path string) (abs string, outside bool, err error) {
	abs, err = Resolve(p.root, path)
	if err != nil {
		return "", false, err
	}
	return abs, !p.Contains(abs), nil
}

// Contains reports whether an already resolved path is inside the project
// root or an allowed folder.
func (p *Paths) Contains(abs string) bool {
	if within(p.root, abs) {
		return true
	}
	for _, a := range p.allowed {
		if within(a, abs) {
			return true
		}
	}
	return false
}

// Resolve makes path absolute against base and resolves symbolic links. If
// the path does not exist, the deepest existing parent is resolved and the
// missing tail is appended, so a new file under a symlinked folder maps to its
// real location.
func Resolve(base, path string) (string, error) {
	if path == "" {
		return "", errors.New("path is empty")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return evalDeepest(abs)
}

func evalDeepest(abs string) (string, error) {
	var tail []string
	cur := abs
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return real, nil
		}
		// An entry that exists but cannot be resolved (dangling link, loop)
		// must not be skipped, or a link could hide its real target.
		if _, lerr := os.Lstat(cur); lerr == nil {
			return "", err
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func within(dir, path string) bool {
	if dir == path {
		return true
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
