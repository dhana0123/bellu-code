package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Resource is one MCP resource offered by a connected server.
type Resource struct {
	Server      string `json:"server"`
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
}

// PromptInfo describes one MCP prompt of a connected server.
type PromptInfo struct {
	Server      string   `json:"server"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Arguments   []string `json:"arguments,omitempty"`
}

// PromptMessage is one message returned by prompts/get, reduced to text.
type PromptMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type liveSession struct {
	name    string
	session *sdk.ClientSession
}

// connectedSessions returns the sessions of connected servers, sorted by name.
func (m *Manager) connectedSessions() []liveSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []liveSession
	for name, e := range m.servers {
		if e.status.Status == StateConnected && e.session != nil {
			out = append(out, liveSession{name, e.session})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func (m *Manager) sessionOf(server string) (*sdk.ClientSession, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.servers[server]
	if !ok || e.status.Status != StateConnected || e.session == nil {
		return nil, 0, fmt.Errorf("mcp server %q is not connected", server)
	}
	return e.session, timeoutOf(e.cfg), nil
}

// Resources lists the resources of every connected server, ordered by server.
// A server that fails to list is reported in the error map and contributes
// nothing; the other servers are unaffected.
func (m *Manager) Resources(ctx context.Context) ([]Resource, map[string]error) {
	var out []Resource
	errs := map[string]error{}
	for _, ls := range m.connectedSessions() {
		list, err := listResources(ctx, ls.name, ls.session)
		if err != nil {
			errs[ls.name] = err
			continue
		}
		out = append(out, list...)
	}
	return out, errs
}

func listResources(ctx context.Context, server string, s *sdk.ClientSession) ([]Resource, error) {
	var out []Resource
	cursor := ""
	for {
		res, err := s.ListResources(ctx, &sdk.ListResourcesParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, r := range res.Resources {
			out = append(out, Resource{Server: server, URI: r.URI, Name: r.Name,
				Description: r.Description, MIMEType: r.MIMEType})
		}
		if res.NextCursor == "" {
			return out, nil
		}
		cursor = res.NextCursor
	}
}

// ReadResource reads a resource and returns its text parts joined together and
// the MIME type of the first part. Binary parts are skipped.
func (m *Manager) ReadResource(ctx context.Context, server, uri string) (string, string, error) {
	s, limit, err := m.sessionOf(server)
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := s.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
	if err != nil {
		return "", "", timeoutErr(ctx, err, "read resource", limit)
	}
	var parts []string
	mime := ""
	for _, c := range res.Contents {
		if c == nil || (c.Text == "" && len(c.Blob) > 0) {
			continue
		}
		if mime == "" {
			mime = c.MIMEType
		}
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n"), mime, nil
}

// Prompts lists the prompts of every connected server, ordered by server. A
// server that fails to list is skipped.
func (m *Manager) Prompts(ctx context.Context) []PromptInfo {
	var out []PromptInfo
	for _, ls := range m.connectedSessions() {
		cursor := ""
		var list []PromptInfo
		ok := true
		for {
			res, err := ls.session.ListPrompts(ctx, &sdk.ListPromptsParams{Cursor: cursor})
			if err != nil {
				ok = false
				break
			}
			for _, p := range res.Prompts {
				pi := PromptInfo{Server: ls.name, Name: p.Name, Description: p.Description}
				for _, a := range p.Arguments {
					pi.Arguments = append(pi.Arguments, a.Name)
				}
				list = append(list, pi)
			}
			if res.NextCursor == "" {
				break
			}
			cursor = res.NextCursor
		}
		if ok {
			out = append(out, list...)
		}
	}
	return out
}

// GetPrompt calls prompts/get and returns the messages as text.
func (m *Manager) GetPrompt(ctx context.Context, server, name string, args map[string]string) ([]PromptMessage, error) {
	s, limit, err := m.sessionOf(server)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := s.GetPrompt(ctx, &sdk.GetPromptParams{Name: name, Arguments: args})
	if err != nil {
		return nil, timeoutErr(ctx, err, "get prompt", limit)
	}
	var out []PromptMessage
	for _, msg := range res.Messages {
		if msg == nil {
			continue
		}
		out = append(out, PromptMessage{Role: string(msg.Role), Text: contentText(msg.Content)})
	}
	return out, nil
}

func contentText(c sdk.Content) string {
	switch v := c.(type) {
	case *sdk.TextContent:
		return v.Text
	case *sdk.EmbeddedResource:
		if v.Resource != nil {
			return v.Resource.Text
		}
	}
	return ""
}

// MapPromptArgs maps whitespace-separated positional tokens in input onto the
// declared argument names in order. When there are more tokens than names, the
// surplus tokens are joined with single spaces into the last argument. Names
// without a token are left out of the result.
func MapPromptArgs(names []string, input string) map[string]string {
	out := map[string]string{}
	toks := strings.Fields(input)
	for i, n := range names {
		if i >= len(toks) {
			break
		}
		if i == len(names)-1 {
			out[n] = strings.Join(toks[i:], " ")
			break
		}
		out[n] = toks[i]
	}
	return out
}

// listsResources reports whether the server lists at least one resource.
func listsResources(ctx context.Context, s *sdk.ClientSession, limit time.Duration) bool {
	if init := s.InitializeResult(); init == nil || init.Capabilities == nil || init.Capabilities.Resources == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := s.ListResources(ctx, &sdk.ListResourcesParams{})
	return err == nil && len(res.Resources) > 0
}
