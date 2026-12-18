package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"path/filepath"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

// folderPaths returns the path rules of a session folder, one per folder.
func folderPaths(base *tool.Paths) func(dir string) (*tool.Paths, error) {
	var mu sync.Mutex
	cache := map[string]*tool.Paths{}
	return func(dir string) (*tool.Paths, error) {
		mu.Lock()
		defer mu.Unlock()
		if p, ok := cache[dir]; ok {
			return p, nil
		}
		p, err := base.In(dir)
		if err != nil {
			return nil, err
		}
		cache[dir] = p
		return p, nil
	}
}

// folderSnapshots opens one snapshot store per session folder, keyed like
// the project's own store by a hash of the folder.
func folderSnapshots(dataDir, projectID string, enabled bool, logger *log.Logger) func(dir string) *snapshot.Store {
	var mu sync.Mutex
	cache := map[string]*snapshot.Store{}
	return func(dir string) *snapshot.Store {
		mu.Lock()
		defer mu.Unlock()
		if s, ok := cache[dir]; ok {
			return s
		}
		sum := sha256.Sum256([]byte(dir))
		s, err := snapshot.Open(context.Background(), snapshot.Options{
			DataDir: filepath.Join(dataDir, "snapshot", projectID, hex.EncodeToString(sum[:8])),
			Root:    dir, Enabled: enabled,
		})
		if err != nil {
			logger.Printf("snapshots of %s disabled: %v", dir, err)
			s = snapshot.Disabled()
		}
		cache[dir] = s
		return s
	}
}

// worktreeHost gives the worktree tool the HTTP core's worktree actions.
// core is set once the core exists, before any turn runs.
type worktreeHost struct{ core *httpapi.Core }

var errNoCore = errors.New("worktrees are not ready")

func (h *worktreeHost) Create(ctx context.Context, sessionID, branch string) (worktree.Worktree, error) {
	if h.core == nil {
		return worktree.Worktree{}, errNoCore
	}
	return h.core.CreateWorktree(ctx, sessionID, branch)
}

func (h *worktreeHost) Leave(ctx context.Context, sessionID string, force bool) (string, error) {
	if h.core == nil {
		return "", errNoCore
	}
	return h.core.LeaveWorktree(ctx, sessionID, force)
}

func (h *worktreeHost) Switch(ctx context.Context, sessionID, dir string) error {
	if h.core == nil {
		return errNoCore
	}
	_, err := h.core.SwitchSession(ctx, sessionID, dir)
	return err
}
