package api

import "context"

// Routes of the skill file edit and the MCP sign-in (Requirements 21.141 and
// 21.142). api/openapi.json lists all three.
var (
	rSkillFileGet = route{"GET", "/api/skill/{name}/file"}
	rSkillFilePut = route{"PUT", "/api/skill/{name}/file"}
	rMCPAuth      = route{"POST", "/api/mcp/{name}/auth"}
)

// skillFileRoutes lists the routes of this file; pages_ext_test.go checks them
// against api/openapi.json and sends each one.
var skillFileRoutes = []route{rSkillFileGet, rSkillFilePut, rMCPAuth}

// SkillFile is the file of a skill. Editable is false for installed and plugin
// skills; SaveTo is the file a save creates when it is not Path.
type SkillFile struct {
	Path     string `json:"path"`
	Text     string `json:"text"`
	Editable bool   `json:"editable"`
	SaveTo   string `json:"save_to,omitempty"`
}

// SkillFile reads the file of a skill.
func (c *Client) SkillFile(ctx context.Context, name string) (SkillFile, error) {
	var v SkillFile
	err := c.call(ctx, rSkillFileGet, []string{name}, nil, nil, &v)
	return v, err
}

// WriteSkillFile writes the text of a skill file and returns the skill. A Core
// rejection is returned as the Core error, so the caller can show its message
// and keep the text (Requirement 21.142).
func (c *Client) WriteSkillFile(ctx context.Context, name, text string) (SkillInfo, error) {
	var v SkillInfo
	err := c.call(ctx, rSkillFilePut, []string{name}, nil, map[string]string{"text": text}, &v)
	return v, err
}

// MCPAuthStart is the sign-in the Core started for a remote MCP server: the
// URL to open in a browser. Code is empty unless the Core sends a device code.
type MCPAuthStart struct {
	URL  string `json:"url"`
	Code string `json:"code,omitempty"`
}

// MCPAuth starts the sign-in of an MCP server that needs authentication.
func (c *Client) MCPAuth(ctx context.Context, name string) (MCPAuthStart, error) {
	var v MCPAuthStart
	err := c.call(ctx, rMCPAuth, []string{name}, nil, nil, &v)
	return v, err
}
