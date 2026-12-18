package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/worktree"
	"github.com/google/jsonschema-go/jsonschema"
)

// WorktreeName is the tool name the model calls.
const WorktreeName = "worktree"

// WorktreeHost runs the worktree tool's actions for a session; the HTTP
// core implements it, so the tool and the routes share one code path.
type WorktreeHost interface {
	// Create makes a worktree on branch and switches the session to it.
	Create(ctx context.Context, sessionID, branch string) (worktree.Worktree, error)
	// Leave switches the session back to the project folder and removes the
	// worktree it worked in; it returns that folder.
	Leave(ctx context.Context, sessionID string, force bool) (string, error)
	// Switch sets the session's folder: a worktree, or "" for the project.
	Switch(ctx context.Context, sessionID, dir string) error
}

// Worktree lets the agent work in a git worktree of its own.
type Worktree struct {
	host WorktreeHost
}

var _ Offerer = (*Worktree)(nil)

// NewWorktree builds the worktree tool on a host; nil keeps it off.
func NewWorktree(h WorktreeHost) *Worktree { return &Worktree{host: h} }

func (*Worktree) Name() string { return WorktreeName }

// Offered reports whether worktrees are available on this server.
func (w *Worktree) Offered() bool { return w.host != nil }

func (*Worktree) Description() string {
	return "Work in a git worktree: a separate folder on its own branch, so changes stay off the branch the user has checked out.\n" +
		"- create: makes a worktree on `branch` (a new branch starts at the current commit) and moves this session into it. " +
		"Every later file and shell call works in that folder.\n" +
		"- switch: moves this session to `directory` (a worktree folder), or back to the project folder when `directory` is empty.\n" +
		"- remove: moves this session back to the project folder and deletes its worktree. Uncommitted changes block it unless `force` is set; " +
		"commit the work first if it should be kept. The branch is kept.\n" +
		"Use it when the user asks for isolated work or a separate branch; do not create one on your own initiative."
}

func (*Worktree) InputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"action":    {Type: "string", Enum: []any{"create", "switch", "remove"}, Description: "What to do"},
			"branch":    {Type: "string", Description: "Branch of the new worktree (create)"},
			"directory": {Type: "string", Description: "Worktree folder, or empty for the project folder (switch)"},
			"force":     {Type: "boolean", Description: "Remove even with uncommitted changes (remove)"},
		},
		Required: []string{"action"},
	}
}

type worktreeInput struct {
	Action    string `json:"action"`
	Branch    string `json:"branch"`
	Directory string `json:"directory"`
	Force     bool   `json:"force"`
}

// Target is the action, so allow-always saves "create", "switch" or
// "remove".
func (*Worktree) Target(input json.RawMessage) (Target, error) {
	var in worktreeInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetName, Value: in.Action}, nil
}

func (w *Worktree) Run(ctx context.Context, call Call) (Result, error) {
	var in worktreeInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if w.host == nil {
		return ErrorResult("worktrees are not available on this server"), nil
	}
	switch in.Action {
	case "create":
		if in.Branch == "" {
			return ErrorResult("create needs a branch"), nil
		}
		info, err := w.host.Create(ctx, call.SessionID, in.Branch)
		if err != nil {
			return ErrorResult("could not create the worktree: %v", err), nil
		}
		return Result{
			Text:     fmt.Sprintf("Created worktree %s on branch %s. This session now works in it.", info.Directory, info.Branch),
			Metadata: map[string]any{"directory": info.Directory, "branch": info.Branch},
		}, nil
	case "switch":
		if err := w.host.Switch(ctx, call.SessionID, in.Directory); err != nil {
			return ErrorResult("could not switch: %v", err), nil
		}
		if in.Directory == "" {
			return Result{Text: "This session works in the project folder again.", Metadata: map[string]any{"directory": ""}}, nil
		}
		return Result{Text: "This session now works in " + in.Directory + ".", Metadata: map[string]any{"directory": in.Directory}}, nil
	case "remove":
		dir, err := w.host.Leave(ctx, call.SessionID, in.Force)
		if err != nil {
			return ErrorResult("could not remove the worktree: %v", err), nil
		}
		return Result{Text: "Removed worktree " + dir + ". This session works in the project folder again.",
			Metadata: map[string]any{"removed": dir}}, nil
	}
	return ErrorResult("unknown action %q", in.Action), nil
}
