package api

import (
	"encoding/json"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// CreateSession is the body of session creation; every field is optional.
type CreateSession struct {
	Title     string         `json:"title,omitempty"`
	ProjectID string         `json:"project_id,omitempty"`
	Agent     string         `json:"agent,omitempty"`
	Model     *wire.ModelRef `json:"model,omitempty"`
}

// CommandInfo is a slash command the Core offers.
type CommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
	Plugin      string `json:"plugin,omitempty"`
	Source      string `json:"source"`
}

// SkillInfo is one skill.
type SkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	Source      string `json:"source"`
	Plugin      string `json:"plugin,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// MCPStatus is the state of one MCP server.
type MCPStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Tools  int    `json:"tools"`
	Auth   string `json:"auth"`
	Error  string `json:"error,omitempty"`
}

// PermissionRule is a saved permission rule.
type PermissionRule struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	Tool        string `json:"tool"`
	Pattern     string `json:"pattern"`
	TimeCreated int64  `json:"time_created"`
	TimeUpdated int64  `json:"time_updated"`
}

// CreateRule is the body of rule creation.
type CreateRule struct {
	ProjectID string `json:"project_id"`
	Tool      string `json:"tool"`
	Pattern   string `json:"pattern"`
}

// UpdateRule is the body of a rule update; empty fields are left unchanged.
type UpdateRule struct {
	Tool    string `json:"tool,omitempty"`
	Pattern string `json:"pattern,omitempty"`
}

// Credential is the body of a provider credential. Type is "api" with Key, or
// "oauth" with Access, Refresh and Expires.
type Credential struct {
	Type    string `json:"type,omitempty"`
	Key     string `json:"key,omitempty"`
	Access  string `json:"access,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	Expires int64  `json:"expires,omitempty"`
}

// DeviceStart is the answer that starts a device login.
type DeviceStart struct {
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationUri"`
	VerificationURIComplete string `json:"verificationUriComplete"`
	ExpiresIn               int    `json:"expiresIn"`
	Interval                int    `json:"interval"`
}

// DevicePoll is the answer of a device login poll.
type DevicePoll struct {
	Result string `json:"result"`
}

// Config is the Core configuration as a JSON object. Keys the terminal UI does
// not read are kept as received.
type Config map[string]json.RawMessage

// StatusItem is one composer footer item reported by a plugin.
type StatusItem struct {
	Plugin   string `json:"plugin"`
	ID       string `json:"id"`
	Text     string `json:"text"`
	Severity string `json:"severity"`
}

// ComposerStatus is the footer status of a session's composer.
type ComposerStatus struct {
	Items []StatusItem `json:"items"`
}

// Project is a project known to the Core.
type Project struct {
	ID          string `json:"id"`
	Root        string `json:"root"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Git         bool   `json:"git"`
	Current     bool   `json:"current"`
	Missing     bool   `json:"missing,omitempty"`
	TimeCreated int64  `json:"time_created"`
	LastUsed    int64  `json:"last_used"`
}

// AddProject is the body of project creation.
type AddProject struct {
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Create bool   `json:"create,omitempty"`
}

// Attachment is an uploaded file that a prompt can reference by ID (as a
// wire.FileRef with Kind and UploadID).
type Attachment struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Mime string `json:"mime"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// SessionExport is the export of a session; Session and Messages are decoded,
// the rest is kept raw.
type SessionExport struct {
	Version  int               `json:"version"`
	Session  wire.SessionInfo  `json:"session"`
	Messages []json.RawMessage `json:"messages"`
	Stats    json.RawMessage   `json:"stats"`
}

// DefaultModel is the model the Core picks when none is chosen.
type DefaultModel struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
}
