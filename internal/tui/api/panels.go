package api

import (
	"context"
	"net/url"
)

// Endpoints the Session_View panels read (Requirements 10.5 and 10.6). Each path
// and method is one of api/openapi.json; panels_test.go keeps them in step.
var (
	rTree         = route{"GET", "/api/session/{id}/tree"}
	rFile         = route{"GET", "/api/session/{id}/file"}
	rContext      = route{"GET", "/api/session/{id}/context"}
	rStats        = route{"GET", "/api/session/{id}/stats"}
	rBackground   = route{"GET", "/api/session/{id}/background"}
	rInbox        = route{"GET", "/api/session/{id}/inbox"}
	rShells       = route{"GET", "/api/shell"}
	rWorktrees    = route{"GET", "/api/worktree"}
	rSchedules    = route{"GET", "/api/schedule"}
	rArtifacts    = route{"GET", "/api/artifact"}
	rArtifactView = route{"GET", "/api/artifact/{id}/preview"}
)

// panelRoutes lists the routes above, for tests.
var panelRoutes = []route{rTree, rFile, rContext, rStats, rBackground, rInbox, rShells,
	rWorktrees, rSchedules, rArtifacts, rArtifactView}

// TreeEntry is one entry of a folder listing.
type TreeEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
}

// TreeListing is one folder of the session folder.
type TreeListing struct {
	Path      string      `json:"path"`
	Entries   []TreeEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

// FileContent is the content of one file of the session folder.
type FileContent struct {
	Binary    bool   `json:"binary"`
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

// ContextPart is the estimated token count of one context category.
type ContextPart struct {
	Kind   string `json:"kind"`
	Tokens int    `json:"tokens"`
}

// ContextUsage is the context window use of a session.
type ContextUsage struct {
	Model    string        `json:"model"`
	Limit    int           `json:"limit"`
	Used     int           `json:"used"`
	Measured bool          `json:"measured"`
	Parts    []ContextPart `json:"parts"`
}

// SessionStats is the token and cost statistics of a session.
type SessionStats struct {
	AssistantMessages int     `json:"assistant_messages"`
	UserMessages      int     `json:"user_messages"`
	CacheRead         int64   `json:"cache_read"`
	CacheWrite        int64   `json:"cache_write"`
	Cost              float64 `json:"cost"`
	Input             int64   `json:"input"`
	Output            int64   `json:"output"`
	Reasoning         int64   `json:"reasoning"`
	Limit             int64   `json:"limit"`
	Model             string  `json:"model"`
	Provider          string  `json:"provider"`
}

// BackgroundChild is a subagent running in the background.
type BackgroundChild struct {
	SessionID string `json:"session_id"`
	ParentID  string `json:"parent_session_id"`
	Agent     string `json:"agent"`
}

// ShellInfo is a background shell command.
type ShellInfo struct {
	ID        string `json:"id"`
	Command   string `json:"command"`
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	// Started is the start time in unix milliseconds; the Shells tab of the
	// terminal panel shows the age of the command from it.
	Started int64 `json:"started,omitempty"`
}

// InboxItem is a prompt that waits for a turn of the session.
type InboxItem struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	Seq         int64  `json:"seq"`
	Kind        string `json:"kind"`
	Delivery    string `json:"delivery"`
	Text        string `json:"text,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Status      string `json:"status"`
	TimeCreated int64  `json:"time_created"`
}

// Worktree is a git worktree of a project.
type Worktree struct {
	Directory string `json:"directory"`
	Branch    string `json:"branch"`
	Head      string `json:"head,omitempty"`
}

// ScheduleWhen says when a schedule fires; one field is set.
type ScheduleWhen struct {
	At    string `json:"at,omitempty"`
	Cron  string `json:"cron,omitempty"`
	Every string `json:"every,omitempty"`
	In    string `json:"in,omitempty"`
	TZ    string `json:"tz,omitempty"`
}

// Schedule is a prompt the Core sends to a session on a timetable.
type Schedule struct {
	ID          string       `json:"id"`
	SessionID   string       `json:"session_id"`
	Name        string       `json:"name,omitempty"`
	Prompt      string       `json:"prompt,omitempty"`
	When        ScheduleWhen `json:"when"`
	Status      string       `json:"status"`
	NextDue     int64        `json:"next_due,omitempty"`
	RunCount    int          `json:"run_count,omitempty"`
	LastOutcome string       `json:"last_outcome,omitempty"`
	LastError   string       `json:"last_error,omitempty"`
}

// ArtifactFile is one file of an artifact.
type ArtifactFile struct {
	Path string `json:"path"`
	Size int64  `json:"size,omitempty"`
}

// Artifact is a document or page the agent produced in a session.
type Artifact struct {
	ID          string         `json:"id"`
	SessionID   string         `json:"session_id"`
	Title       string         `json:"title"`
	Entry       string         `json:"entry"`
	Files       []ArtifactFile `json:"files"`
	Version     int            `json:"version"`
	TimeUpdated int64          `json:"time_updated"`
}

// ArtifactPreview is the entry file of an artifact.
type ArtifactPreview struct {
	Content     string `json:"content"`
	ContentType string `json:"content_type"`
	Encoding    string `json:"encoding"`
	Entry       string `json:"entry"`
	Version     int    `json:"version"`
}

// Tree lists one folder of the session folder; an empty path is the folder itself.
func (c *Client) Tree(ctx context.Context, sessionID, path string) (TreeListing, error) {
	var v TreeListing
	err := c.call(ctx, rTree, []string{sessionID}, query("path", path), nil, &v)
	return v, err
}

// File reads one file of the session folder.
func (c *Client) File(ctx context.Context, sessionID, path string) (FileContent, error) {
	var v FileContent
	err := c.call(ctx, rFile, []string{sessionID}, query("path", path), nil, &v)
	return v, err
}

// Context reads the context window use of a session.
func (c *Client) Context(ctx context.Context, sessionID string) (ContextUsage, error) {
	var v ContextUsage
	err := c.call(ctx, rContext, []string{sessionID}, nil, nil, &v)
	return v, err
}

// Stats reads the token and cost statistics of a session.
func (c *Client) Stats(ctx context.Context, sessionID string) (SessionStats, error) {
	var v SessionStats
	err := c.call(ctx, rStats, []string{sessionID}, nil, nil, &v)
	return v, err
}

// Background lists the background subagents of a session.
func (c *Client) Background(ctx context.Context, sessionID string) ([]BackgroundChild, error) {
	return listCall[BackgroundChild](ctx, c, rBackground, []string{sessionID}, nil)
}

// Shells lists the background shell commands of every session.
func (c *Client) Shells(ctx context.Context) ([]ShellInfo, error) {
	return listCall[ShellInfo](ctx, c, rShells, nil, nil)
}

// Inbox lists the prompts that wait for a turn of the session.
func (c *Client) Inbox(ctx context.Context, sessionID string) ([]InboxItem, error) {
	return listCall[InboxItem](ctx, c, rInbox, []string{sessionID}, nil)
}

// Worktrees lists the worktrees of a project; an empty ID is the current project.
func (c *Client) Worktrees(ctx context.Context, projectID string) ([]Worktree, error) {
	return listCall[Worktree](ctx, c, rWorktrees, nil, query("project", projectID))
}

// Schedules lists the schedules of a session.
func (c *Client) Schedules(ctx context.Context, sessionID string) ([]Schedule, error) {
	return listCall[Schedule](ctx, c, rSchedules, nil, query("session_id", sessionID))
}

// Artifacts lists the artifacts of a session.
func (c *Client) Artifacts(ctx context.Context, sessionID string) ([]Artifact, error) {
	return listCall[Artifact](ctx, c, rArtifacts, nil, query("session_id", sessionID))
}

// ArtifactPreview reads the entry file of an artifact.
func (c *Client) ArtifactPreview(ctx context.Context, id string) (ArtifactPreview, error) {
	var v ArtifactPreview
	err := c.call(ctx, rArtifactView, []string{id}, url.Values{}, nil, &v)
	return v, err
}
