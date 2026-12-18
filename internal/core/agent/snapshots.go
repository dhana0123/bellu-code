package agent

import (
	"context"
	"log"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// stepSnapshot tracks the work tree snapshots of one step.
type stepSnapshot struct {
	store *snapshot.Store
	ready chan struct{} // closed when the start snapshot exists or failed
	start snapshot.ID

	once sync.Once
	res  snapResult
}

type snapResult struct {
	start, end snapshot.ID
	changed    []string
	store      *snapshot.Store // the store the snapshots are in
}

// startSnapshot begins capturing the start snapshot in the background.
func (t *turn) startSnapshot() *stepSnapshot {
	// A session switched to a worktree records that folder.
	s := &stepSnapshot{store: t.r.snapshots(), ready: make(chan struct{})}
	if s.store.Mode() != snapshot.ModeGit {
		close(s.ready)
		return s
	}
	go func() {
		defer close(s.ready)
		id, err := s.store.Capture(context.Background())
		if err != nil {
			// The step goes on without file tracking.
			log.Printf("warning: snapshot at step start failed: %v", err)
			return
		}
		s.start = id
	}()
	return s
}

// finish captures the end snapshot once, after the step's tools settled,
// and lists the changed files.
func (s *stepSnapshot) finish(t *turn) snapResult {
	s.once.Do(func() {
		<-s.ready
		if s.start == "" {
			return
		}
		ctx := context.Background()
		end, err := s.store.Capture(ctx)
		if err != nil {
			log.Printf("warning: snapshot at step end failed: %v", err)
			s.res = snapResult{start: s.start, store: s.store}
			return
		}
		changed, err := s.store.Changed(ctx, s.start, end)
		if err != nil {
			log.Printf("warning: snapshot diff failed: %v", err)
		}
		s.res = snapResult{start: s.start, end: end, changed: changed, store: s.store}
	})
	return s.res
}

// publishDiff announces the files a step changed (session.diff).
func (t *turn) publishDiff(msgID string, sr snapResult) {
	if t.r.d.Bus == nil {
		return
	}
	store := sr.store
	if store == nil {
		store = t.r.d.Snapshots
	}
	files, err := store.Diff(context.Background(), sr.start, sr.end, sr.changed, false)
	if err != nil {
		return
	}
	_, _ = t.r.d.Bus.PublishJSON(event.TypeSessionDiff, map[string]any{
		"session_id": t.r.d.SessionID, "message_id": msgID, "files": files,
	})
}
