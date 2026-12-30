package dialogs

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// KindWsChanges is the dialog kind of the `File changes found` Dialog
// (Requirement 22.65). Args: op (WsOpSession or WsOpDraft), session_id,
// directory (the target of a session move), branch (the branch of a Draft_Move)
// and files (JSON list of WsFile).
const KindWsChanges store.DialogKind = "ws_changes"

// Operations the changes Dialog guards.
const (
	WsOpSession = "session" // PATCH /api/session/{id}/directory
	WsOpDraft   = "draft"   // POST /api/worktree with session_id
)

// Effects of the workspace moves (task 23.10). The app registers each with
// app.RegisterEffect.
const (
	// EffWsCheck reads GET /api/session/{id}/diff before a move. Args: op,
	// session_id, directory, branch. The result is WsChecked.
	EffWsCheck store.EffectKind = "ws22_check"
	// EffWsMove calls PATCH /api/session/{id}/directory. Args: session_id,
	// directory (empty is the project folder).
	EffWsMove store.EffectKind = "ws22_move"
	// EffWsDraftCreate calls POST /api/worktree with the session_id. Args:
	// session_id, branch. The result is WsDraftCreated.
	EffWsDraftCreate store.EffectKind = "ws22_draft_create"
	// EffWsDraftSync reads the session after the Draft_Move. Args: session_id,
	// branch. The result is the updated session and WsDraftProgress with an
	// empty stage.
	EffWsDraftSync store.EffectKind = "ws22_draft_sync"
)

// WsFile is one changed file of the session as the changes Dialog lists it.
type WsFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// WsFilesOf converts the changed files of GET /api/session/{id}/diff.
func WsFilesOf(files []wire.FileChange) []WsFile {
	out := make([]WsFile, 0, len(files))
	for _, f := range files {
		out = append(out, WsFile{Path: f.Path, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions})
	}
	return out
}

// WsStatusLetter is the status letter of a change: A, M or D, `?` for any other
// status.
func WsStatusLetter(status string) string {
	switch strings.ToLower(status) {
	case "added", "a":
		return "A"
	case "modified", "m":
		return "M"
	case "deleted", "d":
		return "D"
	}
	return "?"
}

// WsChecked is the result of EffWsCheck: the changed files of the session, or
// the Core message when the diff could not be read.
type WsChecked struct {
	Op        string
	SessionID string
	Directory string
	Branch    string
	Files     []WsFile
	Err       string
}

// WsChangesDecision is the result value of the changes Dialog when the user
// chose `Move session`.
type WsChangesDecision struct {
	Op        string
	SessionID string
	Directory string
	Branch    string
}

// WsChangesState returns the DialogState that opens the changes Dialog.
func WsChangesState(c WsChecked) store.DialogState {
	raw, _ := json.Marshal(c.Files)
	return store.DialogState{Kind: KindWsChanges, Args: map[string]string{
		"op": c.Op, "session_id": c.SessionID, "directory": c.Directory, "branch": c.Branch, "files": string(raw),
	}}
}

// WsChangesDialog lists the changed files of a session and says that only the
// session moves: the Core keeps the changes in the old directory. It offers
// `Move session` and `Cancel` (Requirement 22.65).
type WsChangesDialog struct {
	sty    style
	dec    WsChangesDecision
	files  []WsFile
	choice int // 0 Move session, 1 Cancel
}

// NewWsChanges creates the Dialog.
func NewWsChanges(st store.State, dec WsChangesDecision, files []WsFile) *WsChangesDialog {
	return &WsChangesDialog{sty: styleOf(st), dec: dec, files: files}
}

// Files returns the listed files.
func (d *WsChangesDialog) Files() []WsFile { return d.files }

// Choice is the button under the cursor: "move" or "cancel".
func (d *WsChangesDialog) Choice() string {
	if d.choice == 0 {
		return "move"
	}
	return "cancel"
}

// Key implements Dialog.
func (d *WsChangesDialog) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Text == "n", k.Text == "N":
		return Result{Done: true}
	case k.Is("left"), k.Is("right"), k.Is("tab"), k.Is("shift+tab"), k.Is("h"), k.Is("l"):
		d.choice = 1 - d.choice
	case k.Text == "y", k.Text == "Y":
		return Result{Done: true, Accepted: true, Value: d.dec}
	case k.Is("enter"):
		if d.choice == 0 {
			return Result{Done: true, Accepted: true, Value: d.dec}
		}
		return Result{Done: true}
	}
	return Result{}
}

// Line formats one changed file: `M  path  +a -d`.
func (f WsFile) Line() string {
	return fmt.Sprintf("%s  %s  +%d -%d", WsStatusLetter(f.Status), f.Path, f.Additions, f.Deletions)
}

// Render implements Dialog.
func (d *WsChangesDialog) Render(w, h int) []string {
	notice := []string{
		"The Core keeps these changes in the old directory.",
		"Only the session moves; the changes stay where they are.",
	}
	move, cancel := "  Move session  ", "  Cancel  "
	if d.choice == 0 {
		move = d.sty.paint(tokPrimary, "[ Move session ]")
	} else {
		cancel = d.sty.paint(tokPrimary, "[ Cancel ]")
	}
	tail := []string{"", move + "   " + cancel}
	room := h - 2 - len(notice) - len(tail) - 2
	if room < 1 {
		room = 1
	}
	body := []string{fit(d.sty.paint(tokWarning, fmt.Sprintf("%d changed file(s) in the session:", len(d.files))), w)}
	for i, f := range d.files {
		if i == room {
			body = append(body, fit(d.sty.paint(tokWeak, fmt.Sprintf("  … and %d more", len(d.files)-i)), w))
			break
		}
		body = append(body, fit("  "+f.Line(), w))
	}
	body = append(body, "")
	for _, n := range notice {
		body = append(body, fit(n, w))
	}
	for _, t := range tail {
		body = append(body, fit(t, w))
	}
	return frame("File changes found", body, "←/→ choose  enter confirm  y move  esc cancel", w, h)
}

func init() {
	Register(KindWsChanges, func(env Env, d store.DialogState) *Entry {
		var files []WsFile
		_ = json.Unmarshal([]byte(d.Args["files"]), &files)
		dec := WsChangesDecision{Op: d.Args["op"], SessionID: d.Args["session_id"],
			Directory: d.Args["directory"], Branch: d.Args["branch"]}
		if dec.SessionID == "" {
			dec.SessionID = env.State.Route.SessionID
		}
		return &Entry{Dialog: NewWsChanges(env.State, dec, files), Done: func(_ Env, r Result) Followup {
			c, ok := r.Value.(WsChangesDecision)
			if !ok || !r.Accepted {
				return Followup{}
			}
			return WsRun(c)
		}}
	})
}

// WsRun is what happens after the user agreed to move: the effect of the
// operation, with the Draft_Move progress shown first.
func WsRun(c WsChangesDecision) Followup {
	if c.Op == WsOpDraft {
		return Followup{
			Msgs:    []any{WsDraftProgress{SessionID: c.SessionID, Stage: WsStageCreating}},
			Effects: []store.Effect{store.NewEffect(EffWsDraftCreate, "session_id", c.SessionID, "branch", c.Branch)},
		}
	}
	return Followup{Effects: []store.Effect{store.NewEffect(EffWsMove, "session_id", c.SessionID, "directory", c.Directory)}}
}
