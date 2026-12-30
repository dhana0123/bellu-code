package dialogs

import (
	"math/rand/v2"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindWorktreeName is the dialog kind of the Worktree_Name_Dialog (Requirement
// 21.77). Args: session_id, project_id (both optional).
const KindWorktreeName store.DialogKind = "worktree_name"

// EffWorktreeCreate asks the app to create a worktree. Args: branch, session_id,
// project_id. The result is WorktreeCreated.
const EffWorktreeCreate store.EffectKind = "dlg21_worktree_create"

// KeyGenerateName fills the input with a random two-word name.
const KeyGenerateName = "ctrl+g"

// WorktreeCreated is the result of EffWorktreeCreate. The workspaces dialog
// reloads its list when it sees it.
type WorktreeCreated struct {
	Msg
	Branch string
	Err    string
}

// WorktreeNameDialog is a name input with a `generate name` action.
type WorktreeNameDialog struct {
	input   []rune
	session string
	project string
	rng     *rand.Rand
	sty     style
}

// NewWorktreeName creates the dialog. rng draws the generated names; nil uses
// the global source.
func NewWorktreeName(st store.State, sessionID, projectID string, rng *rand.Rand) *WorktreeNameDialog {
	return &WorktreeNameDialog{session: sessionID, project: projectID, rng: rng, sty: styleOf(st)}
}

// Value returns the text typed so far.
func (d *WorktreeNameDialog) Value() string { return string(d.input) }

// WorktreeCreateArgs is the outcome of the dialog.
type WorktreeCreateArgs struct {
	Branch    string
	SessionID string
	ProjectID string
}

// Key implements Dialog.
func (d *WorktreeNameDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		return Result{Done: true, Accepted: true, Value: WorktreeCreateArgs{
			Branch: WorktreeBranch(d.Value(), d.rng), SessionID: d.session, ProjectID: d.project}}
	case k.Is(KeyGenerateName):
		d.input = []rune(GenerateName(d.rng))
	case k.Is("backspace"):
		if n := len(d.input); n > 0 {
			d.input = d.input[:n-1]
		}
	case k.Is("ctrl+u"):
		d.input = nil
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		d.input = append(d.input, []rune(strings.ReplaceAll(k.Text, "\n", " "))...)
	}
	return Result{}
}

// Render implements Dialog.
func (d *WorktreeNameDialog) Render(w, h int) []string {
	line := "> " + d.Value()
	if len(d.input) == 0 {
		line = "> " + d.sty.paint(tokWeak, "name (empty generates one)")
	}
	body := []string{fit(line, w)}
	if len(d.input) > 0 {
		body = append(body, fit(d.sty.paint(tokWeak, "  branch: "+WorktreeBranchPreview(d.Value())), w))
	}
	return frame("New worktree", body, "enter create  ctrl+g generate name  esc cancel", w, h)
}

// WorktreeBranchPreview is the branch the typed text gives; "(generated)" when
// the slug is empty.
func WorktreeBranchPreview(input string) string {
	if s := Slug(input); s != "" {
		return s
	}
	return "(generated)"
}

func init() {
	Register(KindWorktreeName, func(env Env, d store.DialogState) *Entry {
		sid := d.Args["session_id"]
		if sid == "" {
			sid = env.State.Route.SessionID
		}
		return &Entry{Dialog: NewWorktreeName(env.State, sid, d.Args["project_id"], nil),
			Done: func(_ Env, r Result) Followup {
				a, ok := r.Value.(WorktreeCreateArgs)
				if !ok || !r.Accepted {
					return Followup{}
				}
				return Followup{Effects: []store.Effect{store.NewEffect(EffWorktreeCreate,
					"branch", a.Branch, "session_id", a.SessionID, "project_id", a.ProjectID)}}
			}}
	})
}
