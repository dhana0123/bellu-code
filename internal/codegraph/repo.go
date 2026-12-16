package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// RepoID returns the repository id: the first 16 hex characters of the SHA256
// of the cleaned absolute real path of root.
func RepoID(root string) (string, error) {
	real, err := realRoot(root)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(real))
	return hex.EncodeToString(sum[:])[:16], nil
}

func realRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("codegraph: resolve %s: %w", root, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("codegraph: resolve %s: %w", root, err)
	}
	return filepath.Clean(real), nil
}

// Revision names the state of the checkout at root. files must be the result
// of Walk on the same root. It returns the git HEAD commit when the worktree
// is clean, "HEAD+dirty-<hash>" when it has changes, and "worktree-<hash>"
// when root is not a git repository (or has no commit yet). The hash covers the
// sorted (path, sha256) pairs. Git is read with go-git; no process is started.
func Revision(root string, files []File) (string, error) {
	repo, err := git.PlainOpen(root)
	if err != nil {
		if errors.Is(err, git.ErrRepositoryNotExists) {
			return "worktree-" + filesDigest(files), nil
		}
		return "", fmt.Errorf("codegraph: open git repository: %w", err)
	}
	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return "worktree-" + filesDigest(files), nil
		}
		return "", fmt.Errorf("codegraph: read HEAD: %w", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", fmt.Errorf("codegraph: open worktree: %w", err)
	}
	status, err := wt.Status()
	if err != nil {
		return "", fmt.Errorf("codegraph: git status: %w", err)
	}
	if status.IsClean() {
		return head.Hash().String(), nil
	}
	return "HEAD+dirty-" + filesDigest(files), nil
}

// filesDigest hashes the sorted (path, sha256) pairs and returns the first 12
// hex characters.
func filesDigest(files []File) string {
	sorted := append([]File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, f := range sorted {
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.SHA256))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
