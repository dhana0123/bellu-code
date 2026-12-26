package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/url"
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Every endpoint the client calls. The paths and methods are those of
// api/openapi.json; openapi_coverage_test.go keeps them in step.
var (
	rInfo            = route{"GET", "/api/info"}
	rSessions        = route{"GET", "/api/session"}
	rSessionCreate   = route{"POST", "/api/session"}
	rSession         = route{"GET", "/api/session/{id}"}
	rSessionPatch    = route{"PATCH", "/api/session/{id}"}
	rSessionDelete   = route{"DELETE", "/api/session/{id}"}
	rMessages        = route{"GET", "/api/session/{id}/message"}
	rPrompt          = route{"POST", "/api/session/{id}/prompt"}
	rCommandRun      = route{"POST", "/api/session/{id}/command"}
	rShell           = route{"POST", "/api/session/{id}/shell"}
	rInterrupt       = route{"POST", "/api/session/{id}/interrupt"}
	rFork            = route{"POST", "/api/session/{id}/fork"}
	rRevert          = route{"POST", "/api/session/{id}/revert"}
	rUnrevert        = route{"POST", "/api/session/{id}/unrevert"}
	rCompact         = route{"POST", "/api/session/{id}/compact"}
	rExport          = route{"GET", "/api/session/{id}/export"}
	rDiff            = route{"GET", "/api/session/{id}/diff"}
	rFind            = route{"GET", "/api/session/{id}/find"}
	rUpload          = route{"POST", "/api/session/{id}/upload"}
	rComposerStatus  = route{"GET", "/api/session/{id}/composer-status"}
	rPermissions     = route{"GET", "/api/permission/request"}
	rPermissionReply = route{"POST", "/api/session/{id}/permission/{request_id}/reply"}
	rQuestions       = route{"GET", "/api/question"}
	rQuestionReply   = route{"POST", "/api/session/{id}/question/{question_id}/reply"}
	rQuestionDismiss = route{"POST", "/api/session/{id}/question/{question_id}/dismiss"}
	rRules           = route{"GET", "/api/permission/rule"}
	rRuleCreate      = route{"POST", "/api/permission/rule"}
	rRuleUpdate      = route{"PATCH", "/api/permission/rule/{rule_id}"}
	rRuleDelete      = route{"DELETE", "/api/permission/rule/{rule_id}"}
	rProviders       = route{"GET", "/api/provider"}
	rCredentialPut   = route{"PUT", "/api/credential/{provider}"}
	rCredentialDel   = route{"DELETE", "/api/credential/{provider}"}
	rDeviceStart     = route{"POST", "/api/intel/device/start"}
	rDevicePoll      = route{"POST", "/api/intel/device/poll"}
	rModels          = route{"GET", "/api/model"}
	rDefaultModel    = route{"GET", "/api/model/default"}
	rAgents          = route{"GET", "/api/agent"}
	rCommands        = route{"GET", "/api/command"}
	rSkills          = route{"GET", "/api/skill"}
	rMCP             = route{"GET", "/api/mcp"}
	rConfig          = route{"GET", "/api/config"}
	rConfigPatch     = route{"PATCH", "/api/config"}
	rProjects        = route{"GET", "/api/project"}
	rProjectCreate   = route{"POST", "/api/project"}
	rProjectDelete   = route{"DELETE", "/api/project/{id}"}
)

// terminalRoute is the WebSocket route of a session's shell. It is not part of
// api/openapi.json, which describes HTTP operations only.
var terminalRoute = route{"GET", "/api/session/{id}/terminal"}

// allRoutes lists every HTTP route above, for tests.
var allRoutes = []route{
	rInfo, rSessions, rSessionCreate, rSession, rSessionPatch, rSessionDelete, rMessages,
	rPrompt, rCommandRun, rShell, rInterrupt, rFork, rRevert, rUnrevert, rCompact, rExport,
	rDiff, rFind, rUpload, rComposerStatus, rPermissions, rPermissionReply, rQuestions,
	rQuestionReply, rQuestionDismiss, rRules, rRuleCreate, rRuleUpdate, rRuleDelete,
	rProviders, rCredentialPut, rCredentialDel, rDeviceStart, rDevicePoll, rModels,
	rDefaultModel, rAgents, rCommands, rSkills, rMCP, rConfig, rConfigPatch, rProjects,
	rProjectCreate, rProjectDelete,
}

func listCall[T any](ctx context.Context, c *Client, r route, vals []string, q url.Values) ([]T, error) {
	var l wire.List[T]
	if err := c.call(ctx, r, vals, q, nil, &l); err != nil {
		return nil, err
	}
	return l.Data, nil
}

func query(kv ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q
}

// ---- Core ----

// Info reads the public info route.
func (c *Client) Info(ctx context.Context) (wire.Info, error) {
	var v wire.Info
	err := c.call(ctx, rInfo, nil, nil, nil, &v)
	return v, err
}

// ---- Sessions ----

// Sessions lists the sessions of a project; an empty projectID selects the
// project of the Core's working directory.
func (c *Client) Sessions(ctx context.Context, projectID string) ([]wire.SessionInfo, error) {
	return listCall[wire.SessionInfo](ctx, c, rSessions, nil, query("project", projectID))
}

// AllSessions lists the sessions of every project.
func (c *Client) AllSessions(ctx context.Context) ([]wire.SessionInfo, error) {
	return listCall[wire.SessionInfo](ctx, c, rSessions, nil, query("all", "true"))
}

// Session reads one session.
func (c *Client) Session(ctx context.Context, id string) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	err := c.call(ctx, rSession, []string{id}, nil, nil, &v)
	return v, err
}

// CreateSession creates a session.
func (c *Client) CreateSession(ctx context.Context, in CreateSession) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	err := c.call(ctx, rSessionCreate, nil, nil, in, &v)
	return v, err
}

// Messages loads the messages of a session with their parts, oldest first.
func (c *Client) Messages(ctx context.Context, sessionID string) ([]wire.MessageWithParts, error) {
	return listCall[wire.MessageWithParts](ctx, c, rMessages, []string{sessionID}, nil)
}

// Prompt submits a prompt (Requirement 5.2).
func (c *Client) Prompt(ctx context.Context, sessionID string, in wire.PromptRequest) error {
	return c.call(ctx, rPrompt, []string{sessionID}, nil, in, nil)
}

// Command runs a slash command with its argument text (Requirement 5.5).
func (c *Client) Command(ctx context.Context, sessionID, name, args string) error {
	body := struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments,omitempty"`
	}{name, args}
	return c.call(ctx, rCommandRun, []string{sessionID}, nil, body, nil)
}

// Shell runs a shell command in the session, without the leading "!"
// (Requirement 5.9).
func (c *Client) Shell(ctx context.Context, sessionID, cmd string) error {
	body := struct {
		Command string `json:"command"`
	}{cmd}
	return c.call(ctx, rShell, []string{sessionID}, nil, body, nil)
}

// Interrupt stops the running turn of a session (Requirement 9.16).
func (c *Client) Interrupt(ctx context.Context, sessionID string) error {
	return c.call(ctx, rInterrupt, []string{sessionID}, nil, nil, nil)
}

// Fork creates a session from an existing one, up to messageID when set
// (Requirement 9.9).
func (c *Client) Fork(ctx context.Context, sessionID, messageID string) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	body := struct {
		MessageID string `json:"message_id,omitempty"`
	}{messageID}
	err := c.call(ctx, rFork, []string{sessionID}, nil, body, &v)
	return v, err
}

// Revert reverts the session to messageID; files also restores the files.
func (c *Client) Revert(ctx context.Context, sessionID, messageID string, files bool) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	body := struct {
		MessageID string `json:"message_id"`
		Files     bool   `json:"files,omitempty"`
	}{messageID, files}
	err := c.call(ctx, rRevert, []string{sessionID}, nil, body, &v)
	return v, err
}

// Unrevert undoes a revert.
func (c *Client) Unrevert(ctx context.Context, sessionID string) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	err := c.call(ctx, rUnrevert, []string{sessionID}, nil, nil, &v)
	return v, err
}

// Compact asks the Core to compact the session context.
func (c *Client) Compact(ctx context.Context, sessionID string) error {
	return c.call(ctx, rCompact, []string{sessionID}, nil, struct{}{}, nil)
}

// Export reads the export of a session.
func (c *Client) Export(ctx context.Context, sessionID string) (SessionExport, error) {
	var v SessionExport
	err := c.call(ctx, rExport, []string{sessionID}, nil, nil, &v)
	return v, err
}

// Rename sets the session title (Requirements 9.5, 9.6 validate it first).
func (c *Client) Rename(ctx context.Context, sessionID, title string) (wire.SessionInfo, error) {
	var v wire.SessionInfo
	body := struct {
		Title string `json:"title"`
	}{title}
	err := c.call(ctx, rSessionPatch, []string{sessionID}, nil, body, &v)
	return v, err
}

// Delete removes a session.
func (c *Client) Delete(ctx context.Context, sessionID string) error {
	return c.call(ctx, rSessionDelete, []string{sessionID}, nil, nil, nil)
}

// Diff reads the changed files of a session; patches asks for the patch text.
func (c *Client) Diff(ctx context.Context, sessionID string, patches bool) ([]wire.FileChange, error) {
	var v struct {
		Files []wire.FileChange `json:"files"`
	}
	q := url.Values{}
	if patches {
		q.Set("patch", "true")
	}
	err := c.call(ctx, rDiff, []string{sessionID}, q, nil, &v)
	return v.Files, err
}

// ---- Permissions and questions ----

// Permissions lists the pending permission requests of every session.
func (c *Client) Permissions(ctx context.Context) ([]wire.PermissionRequest, error) {
	return listCall[wire.PermissionRequest](ctx, c, rPermissions, nil, nil)
}

// ReplyPermission answers a permission request (Requirement 8.2).
func (c *Client) ReplyPermission(ctx context.Context, sessionID, requestID string, reply wire.PermissionReply) error {
	return c.call(ctx, rPermissionReply, []string{sessionID, requestID}, nil, reply, nil)
}

// Questions lists the pending questions of every session.
func (c *Client) Questions(ctx context.Context) ([]wire.QuestionRequest, error) {
	return listCall[wire.QuestionRequest](ctx, c, rQuestions, nil, nil)
}

// ReplyQuestion answers a question with one answer list per item
// (Requirement 8.7).
func (c *Client) ReplyQuestion(ctx context.Context, sessionID, questionID string, answers [][]string) error {
	return c.call(ctx, rQuestionReply, []string{sessionID, questionID}, nil, wire.QuestionReplyBody{Answers: answers}, nil)
}

// DismissQuestion dismisses a question, with an optional message
// (Requirement 8.8).
func (c *Client) DismissQuestion(ctx context.Context, sessionID, questionID, message string) error {
	body := struct {
		Message string `json:"message,omitempty"`
	}{message}
	return c.call(ctx, rQuestionDismiss, []string{sessionID, questionID}, nil, body, nil)
}

// PermissionRules lists the saved rules of a project.
func (c *Client) PermissionRules(ctx context.Context, projectID string) ([]PermissionRule, error) {
	return listCall[PermissionRule](ctx, c, rRules, nil, query("project", projectID))
}

// CreateRule saves a permission rule (Requirement 8.11).
func (c *Client) CreateRule(ctx context.Context, in CreateRule) (PermissionRule, error) {
	var v PermissionRule
	err := c.call(ctx, rRuleCreate, nil, nil, in, &v)
	return v, err
}

// UpdateRule changes a permission rule.
func (c *Client) UpdateRule(ctx context.Context, id string, in UpdateRule) (PermissionRule, error) {
	var v PermissionRule
	err := c.call(ctx, rRuleUpdate, []string{id}, nil, in, &v)
	return v, err
}

// DeleteRule removes a permission rule.
func (c *Client) DeleteRule(ctx context.Context, id string) error {
	return c.call(ctx, rRuleDelete, []string{id}, nil, nil, nil)
}

// ---- Catalog ----

// Providers lists the providers.
func (c *Client) Providers(ctx context.Context) ([]wire.ProviderEntry, error) {
	return listCall[wire.ProviderEntry](ctx, c, rProviders, nil, nil)
}

// ProviderAuth stores the credential of a provider.
func (c *Client) ProviderAuth(ctx context.Context, provider string, cred Credential) error {
	return c.call(ctx, rCredentialPut, []string{provider}, nil, cred, nil)
}

// RemoveProviderAuth deletes the credential of a provider.
func (c *Client) RemoveProviderAuth(ctx context.Context, provider string) error {
	return c.call(ctx, rCredentialDel, []string{provider}, nil, nil, nil)
}

// ProviderLogin starts the device login of the Bellu account.
func (c *Client) ProviderLogin(ctx context.Context) (DeviceStart, error) {
	var v DeviceStart
	err := c.call(ctx, rDeviceStart, nil, nil, nil, &v)
	return v, err
}

// PollLogin polls the device login started by ProviderLogin.
func (c *Client) PollLogin(ctx context.Context) (DevicePoll, error) {
	var v DevicePoll
	err := c.call(ctx, rDevicePoll, nil, nil, nil, &v)
	return v, err
}

// Models lists the models, of one provider when providerID is set.
func (c *Client) Models(ctx context.Context, providerID string) ([]wire.ModelEntry, error) {
	return listCall[wire.ModelEntry](ctx, c, rModels, nil, query("provider", providerID))
}

// DefaultModel reads the model the Core picks when none is chosen.
func (c *Client) DefaultModel(ctx context.Context) (DefaultModel, error) {
	var v DefaultModel
	err := c.call(ctx, rDefaultModel, nil, nil, nil, &v)
	return v, err
}

// Agents lists the agents.
func (c *Client) Agents(ctx context.Context) ([]wire.AgentEntry, error) {
	return listCall[wire.AgentEntry](ctx, c, rAgents, nil, nil)
}

// Commands lists the slash commands; sessionID, when set, adds the commands of
// that session's folder.
func (c *Client) Commands(ctx context.Context, sessionID string) ([]CommandInfo, error) {
	return listCall[CommandInfo](ctx, c, rCommands, nil, query("session", sessionID))
}

// Skills lists the skills.
func (c *Client) Skills(ctx context.Context) ([]SkillInfo, error) {
	var v struct {
		Skills []SkillInfo `json:"skills"`
	}
	err := c.call(ctx, rSkills, nil, nil, nil, &v)
	return v.Skills, err
}

// MCP lists the MCP servers and their state.
func (c *Client) MCP(ctx context.Context) ([]MCPStatus, error) {
	return listCall[MCPStatus](ctx, c, rMCP, nil, nil)
}

// ---- Config ----

// Config reads the Core configuration.
func (c *Client) Config(ctx context.Context) (Config, error) {
	var v Config
	err := c.call(ctx, rConfig, nil, nil, nil, &v)
	return v, err
}

// PatchConfig merges patch into the Core configuration and returns the result.
func (c *Client) PatchConfig(ctx context.Context, patch map[string]any) (Config, error) {
	var v Config
	err := c.call(ctx, rConfigPatch, nil, nil, patch, &v)
	return v, err
}

// ---- Files and composer ----

// FindFiles returns the paths, relative to the session folder, that contain
// query's characters in order, best match first; at most limit (50 when 0).
func (c *Client) FindFiles(ctx context.Context, sessionID, query string, limit int) ([]string, error) {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	var v struct {
		Paths []string `json:"paths"`
	}
	q := url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}}
	err := c.call(ctx, rFind, []string{sessionID}, q, nil, &v)
	return v.Paths, err
}

// Upload sends a file to the session and returns the attachment to reference
// from a prompt (Requirement 5.10). The Core takes the bytes base64-encoded in
// a JSON body.
func (c *Client) Upload(ctx context.Context, sessionID, name, mime string, r io.Reader) (Attachment, error) {
	var buf bytes.Buffer
	enc := base64.NewEncoder(base64.StdEncoding, &buf)
	if _, err := io.Copy(enc, r); err != nil {
		return Attachment{}, err
	}
	if err := enc.Close(); err != nil {
		return Attachment{}, err
	}
	body := struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
		Data string `json:"data"`
	}{name, mime, buf.String()}
	var v Attachment
	err := c.call(ctx, rUpload, []string{sessionID}, nil, body, &v)
	return v, err
}

// ComposerStatus reads the composer footer items of a session.
func (c *Client) ComposerStatus(ctx context.Context, sessionID string) (ComposerStatus, error) {
	var v ComposerStatus
	err := c.call(ctx, rComposerStatus, []string{sessionID}, nil, nil, &v)
	return v, err
}

// ---- Projects ----

// Projects lists the projects.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	return listCall[Project](ctx, c, rProjects, nil, nil)
}

// AddProject registers a project folder.
func (c *Client) AddProject(ctx context.Context, in AddProject) (Project, error) {
	var v Project
	err := c.call(ctx, rProjectCreate, nil, nil, in, &v)
	return v, err
}

// RemoveProject unregisters a project.
func (c *Client) RemoveProject(ctx context.Context, id string) error {
	return c.call(ctx, rProjectDelete, []string{id}, nil, nil, nil)
}
