package api

import (
	"context"
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Routes of the worktree dialogs and the shell output dialog (Requirement 21).
var (
	rWorktreeCreate  = route{"POST", "/api/worktree"}
	rWorktreeRemove  = route{"POST", "/api/worktree/remove"}
	rSessionDir      = route{"PATCH", "/api/session/{id}/directory"}
	rShellGet        = route{"GET", "/api/shell/{id}"}
	rShellOutputPage = route{"GET", "/api/shell/{id}/output"}
)

// ext21Routes lists the routes of this file and mcp_ext.go. ext21_test.go checks
// them against api/openapi.json and sends each one.
var ext21Routes = []route{rSkillActivate, rWorktreeCreate, rWorktreeRemove, rSessionDir, rShellGet, rShellOutputPage}

// WorktreeCreate is the body of worktree creation. SessionID, when set, makes
// the Core switch that session to the new worktree.
type WorktreeCreate struct {
	Branch    string `json:"branch"`
	ProjectID string `json:"project_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// CreateWorktree creates a worktree on a branch (Requirement 21.77).
func (c *Client) CreateWorktree(ctx context.Context, in WorktreeCreate) error {
	return c.call(ctx, rWorktreeCreate, nil, nil, in, nil)
}

// RemoveWorktree removes the worktree in directory. force removes it even with
// uncommitted changes (Requirement 21.78).
func (c *Client) RemoveWorktree(ctx context.Context, directory, projectID string, force bool) error {
	body := struct {
		Directory string `json:"directory"`
		ProjectID string `json:"project_id,omitempty"`
		Force     bool   `json:"force,omitempty"`
	}{directory, projectID, force}
	return c.call(ctx, rWorktreeRemove, nil, nil, body, nil)
}

// SetSessionDirectory sets the folder a session works in; an empty directory
// switches back to the project folder (Requirement 21.76).
func (c *Client) SetSessionDirectory(ctx context.Context, sessionID, directory string) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	body := struct {
		Directory string `json:"directory"`
	}{directory}
	err := c.call(ctx, rSessionDir, []string{sessionID}, nil, body, &v)
	return v, err
}

// ShellRecord is the state of one shell as GET /api/shell/{id} reports it.
type ShellRecord struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	Status   string `json:"status"` // running, exited or killed
	ExitCode *int   `json:"exit_code,omitempty"`
	Size     int64  `json:"size"`
}

// ShellRecord reads one shell.
func (c *Client) ShellRecord(ctx context.Context, id string) (ShellRecord, error) {
	var v ShellRecord
	err := c.call(ctx, rShellGet, []string{id}, nil, nil, &v)
	return v, err
}

// ShellOutputPage is one page of shell output.
type ShellOutputPage struct {
	Output    string `json:"output"`
	Cursor    int64  `json:"cursor"` // offset of the next page
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

// ShellOutputFrom reads the output of a shell from the byte offset cursor, at
// most limit bytes (Requirement 21.70).
func (c *Client) ShellOutputFrom(ctx context.Context, id string, cursor int64, limit int) (ShellOutputPage, error) {
	var v ShellOutputPage
	q := query("cursor", strconv.FormatInt(cursor, 10), "limit", strconv.Itoa(limit))
	err := c.call(ctx, rShellOutputPage, []string{id}, q, nil, &v)
	return v, err
}
