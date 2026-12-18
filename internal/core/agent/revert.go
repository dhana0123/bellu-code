package agent

import (
	"context"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// Reverter undoes and redoes the file changes of a session's later steps.
//
// Revert to message M hides M and every later message, and restores each
// file changed by an assistant step after M to its state at the start of the
// earliest such step. The work tree before the revert is kept, so Unrevert
// brings the files back. The next prompt commits the revert: the hidden
// messages are deleted.
type Reverter struct {
	Store *session.Store
	// Snap is the project's snapshot store; nil or disabled only hides
	// messages.
	Snap *snapshot.Store
	// Wake, when set, lets pending input of the session run after Unrevert.
	Wake func(sessionID string)
}

// Revert stages a revert of sessionID to messageID. With files false it only
// hides messages.
func (r *Reverter) Revert(ctx context.Context, sessionID, messageID string, files bool) (session.Session, error) {
	sess, err := r.Store.GetSession(ctx, sessionID)
	if err != nil {
		return session.Session{}, err
	}
	msgs, err := r.Store.Messages(ctx, sessionID)
	if err != nil {
		return session.Session{}, err
	}
	at := -1
	for i, m := range msgs {
		if m.Message.ID == messageID {
			at = i
			break
		}
	}
	if at < 0 {
		return session.Session{}, session.ErrNotFound
	}
	on := files && r.Snap.Mode() == snapshot.ModeGit

	// A revert staged before is undone first; its pre-revert snapshot stays
	// the state that Unrevert returns to.
	var pre snapshot.ID
	if prev := sess.Revert; prev != nil && prev.Snapshot != "" {
		pre = snapshot.ID(prev.Snapshot)
		if prev.Tracked {
			if err := r.Snap.Restore(ctx, filesAt(prev.Files, pre)); err != nil {
				return session.Session{}, err
			}
		}
	} else if on {
		if pre, err = r.Snap.Capture(ctx); err != nil {
			return session.Session{}, err
		}
	}

	rv := session.Revert{MessageID: messageID, Snapshot: string(pre), Files: []session.RevertFile{}}
	if on && pre != "" {
		// Each changed file goes back to the start of the earliest step
		// after the boundary that changed it.
		target := map[string]snapshot.ID{}
		for _, m := range msgs[at+1:] {
			msg := m.Message
			if msg.Role != session.RoleAssistant || msg.SnapshotStart == "" {
				continue
			}
			for _, p := range msg.ChangedFiles {
				if _, seen := target[p]; !seen {
					target[p] = snapshot.ID(msg.SnapshotStart)
				}
			}
		}
		byTree := map[snapshot.ID][]string{}
		for p, id := range target {
			byTree[id] = append(byTree[id], p)
		}
		for id, paths := range byTree {
			sort.Strings(paths)
			changes, err := r.Snap.Diff(ctx, pre, id, paths, false)
			if err != nil {
				return session.Session{}, err
			}
			for _, fc := range changes {
				rv.Files = append(rv.Files, session.RevertFile{Path: fc.Path, Status: fc.Status, Additions: fc.Additions, Deletions: fc.Deletions})
			}
		}
		sort.Slice(rv.Files, func(i, j int) bool { return rv.Files[i].Path < rv.Files[j].Path })
		if err := r.Snap.Restore(ctx, target); err != nil {
			return session.Session{}, err
		}
		rv.Tracked = true
	}
	return r.Store.SetRevert(ctx, sessionID, rv)
}

// Unrevert restores the reverted files from the pre-revert snapshot and
// clears the revert. Without a staged revert it returns the session.
func (r *Reverter) Unrevert(ctx context.Context, sessionID string) (session.Session, error) {
	sess, err := r.Store.GetSession(ctx, sessionID)
	if err != nil {
		return session.Session{}, err
	}
	rv := sess.Revert
	if rv == nil {
		return sess, nil
	}
	if rv.Tracked && rv.Snapshot != "" {
		if err := r.Snap.Restore(ctx, filesAt(rv.Files, snapshot.ID(rv.Snapshot))); err != nil {
			return session.Session{}, err
		}
	}
	out, err := r.Store.ClearRevert(ctx, sessionID)
	if err == nil && r.Wake != nil {
		r.Wake(sessionID)
	}
	return out, err
}

// Commit deletes the messages a staged revert hides. The prompt and compact
// paths call it before new input is stored.
func (r *Reverter) Commit(ctx context.Context, sessionID string) error {
	_, err := r.Store.CommitRevert(ctx, sessionID)
	return err
}

func filesAt(files []session.RevertFile, id snapshot.ID) map[string]snapshot.ID {
	out := make(map[string]snapshot.ID, len(files))
	for _, f := range files {
		out[f.Path] = id
	}
	return out
}
