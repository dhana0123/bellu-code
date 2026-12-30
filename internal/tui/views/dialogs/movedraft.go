package dialogs

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindMoveDraft is the dialog kind of the Draft_Move (Requirement 22.66): the
// Worktree_Name_Dialog of 21.77, then the changes Dialog when the session has
// changed files, then `POST /api/worktree` with the session_id. Argument:
// session_id (the active session when omitted).
const KindMoveDraft store.DialogKind = "move_draft"

// Progress texts of the Draft_Move, shown by the Composer area (Requirement
// 22.67).
const (
	WsStageCreating = "Creating worktree…"
	WsStageMoving   = "Moving session…"
)

// WsDraftProgress sets the progress text of a Draft_Move; an empty Stage ends
// it. The app handles it.
type WsDraftProgress struct {
	SessionID string
	Stage     string
}

// WsDraftCreated is the result of EffWsDraftCreate.
type WsDraftCreated struct {
	SessionID string
	Branch    string
	Err       string
}

// WsDraftFailedTitle is the title of the error toast of a failed Draft_Move.
const WsDraftFailedTitle = "Creating workspace failed"

func init() {
	Register(KindMoveDraft, func(env Env, d store.DialogState) *Entry {
		sid := d.Args["session_id"]
		if sid == "" {
			sid = env.State.Route.SessionID
		}
		if sid == "" {
			return nil
		}
		return &Entry{Dialog: NewWorktreeName(env.State, sid, "", nil), Done: func(_ Env, r Result) Followup {
			a, ok := r.Value.(WorktreeCreateArgs)
			if !ok || !r.Accepted {
				return Followup{}
			}
			return Followup{Effects: []store.Effect{store.NewEffect(EffWsCheck,
				"op", WsOpDraft, "session_id", a.SessionID, "branch", a.Branch)}}
		}}
	})
}
