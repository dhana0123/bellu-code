package httpapi

import (
	"net/http"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/snapshot"
)

// SessionDiffQuery selects the range of GET /api/session/{id}/diff.
type SessionDiffQuery struct {
	MessageID string `json:"message_id,omitempty" jsonschema:"Only the turn of this message; empty covers the whole session"`
	Patch     bool   `json:"patch,omitempty" jsonschema:"Include a unified diff per text file"`
}

// SessionDiff is the response of GET /api/session/{id}/diff.
type SessionDiff struct {
	Mode  string                `json:"mode" jsonschema:"git, or disabled when snapshots are off"`
	Files []snapshot.FileChange `json:"files"`
}

func init() {
	declare(contract.Op{ID: "session.diff", Method: "GET", Path: "/api/session/{id}/diff", Query: SessionDiffQuery{},
		Response: map[int]any{200: SessionDiff{}}, Errors: []int{400, 404}})
}

// sessionDiff serves the files the agent changed: for the whole session, or
// for the turn of one message, from the start snapshot of its first step to
// the end snapshot of its last.
func (c *Core) sessionDiff(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[SessionDiffQuery](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(r.Context(), id)
	if err != nil {
		return err
	}
	msgs, err := c.d.Store.Messages(r.Context(), id)
	if err != nil {
		return err
	}
	snaps := c.snapshotsFor(sess.Directory)
	out := SessionDiff{Mode: string(snaps.Mode()), Files: []snapshot.FileChange{}}
	if out.Mode != string(snapshot.ModeGit) {
		return ok(w, http.StatusOK, out)
	}
	msgs = session.Visible(msgs, sess.Revert)
	turn := ""
	if q.MessageID != "" {
		found := false
		for _, m := range msgs {
			if m.Message.ID == q.MessageID {
				turn, found = m.Message.TurnID, true
				break
			}
		}
		if !found {
			return session.ErrNotFound
		}
	}
	var from, to snapshot.ID
	paths := map[string]bool{}
	for _, m := range msgs {
		msg := m.Message
		if msg.Role != session.RoleAssistant || msg.SnapshotStart == "" || (q.MessageID != "" && msg.TurnID != turn) {
			continue
		}
		if from == "" {
			from = snapshot.ID(msg.SnapshotStart)
		}
		if msg.SnapshotEnd != "" {
			to = snapshot.ID(msg.SnapshotEnd)
		}
		for _, p := range msg.ChangedFiles {
			paths[p] = true
		}
	}
	if from == "" || to == "" || len(paths) == 0 {
		out.Files = append(out.Files, c.outsideChanges(sess, msgs, turn)...)
		return ok(w, http.StatusOK, out)
	}
	list := make([]string, 0, len(paths))
	for p := range paths {
		list = append(list, p)
	}
	sort.Strings(list)
	files, err := snaps.Diff(r.Context(), from, to, list, q.Patch)
	if err != nil {
		return err
	}
	out.Files = append(files, c.outsideChanges(sess, msgs, turn)...)
	return ok(w, http.StatusOK, out)
}
