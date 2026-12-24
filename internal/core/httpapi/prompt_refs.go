package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/google/jsonschema-go/jsonschema"
)

// File_Ref kinds of FileRef.Kind.
const (
	FileRefPath   = "path"
	FileRefUpload = "upload"
	FileRefMCP    = "mcp"
)

// promptFileMaxBytes is the most content of a path or upload File_Ref that
// is read into the attachment at submit time; a larger text file is stored
// by path and read when the request is built.
const promptFileMaxBytes = 1 << 20

// FileRef names a file attached to a prompt.
type FileRef struct {
	Kind     string `json:"kind" jsonschema:"path, upload or mcp"`
	Path     string `json:"path,omitempty" jsonschema:"Path in the session folder when kind is path"`
	UploadID string `json:"upload_id,omitempty" jsonschema:"Upload id of the session when kind is upload"`
	Server   string `json:"server,omitempty" jsonschema:"MCP server when kind is mcp"`
	URI      string `json:"uri,omitempty" jsonschema:"MCP resource URI when kind is mcp"`
	Name     string `json:"name,omitempty" jsonschema:"Display name"`
}

// promptRefs is the JSON stored on the Inbox item of a prompt (session_inbox.refs).
type promptRefs struct {
	Skills []string  `json:"skills,omitempty"`
	Agents []string  `json:"agents,omitempty"`
	Files  []FileRef `json:"files,omitempty"`
}

// resolveSessionRoot builds the Paths of a session: its folder (the project
// folder when it has none) plus the allowed folders of the config. It is the
// one place that builds the Paths of the file routes and the File_Refs.
func (c *Core) resolveSessionRoot(sess session.Session) (*tool.Paths, error) {
	root := c.sessionRoot(sess)
	var allowed []string
	if p := c.cfg().Paths; p != nil {
		allowed = p.Allowed
	}
	return tool.NewPaths(root, allowed)
}

// skillResult lists the skills like skill.list does, before the disabled filter.
func (c *Core) skillResult() skill.Result {
	if c.d.Skills != nil {
		return c.d.Skills()
	}
	opts := []skill.FolderOpt{skill.WithBuiltins(), skill.WithCache(skill.CacheDir(c.d.Home))}
	if sf, ok := c.d.Plugins.(interface{ SkillFolders() []skill.FolderOpt }); ok {
		opts = append(opts, sf.SkillFolders()...)
	}
	return skill.Discover(skill.Folders(c.d.Home, c.d.ProjectDir, c.cfg().Skills, opts...))
}

// submitPrompt is the single path of a user prompt: session.prompt (and the
// skill and command routes) end here. It checks the text, the named skills
// and agents and every File_Ref before anything is stored, then hands the
// prompt to the Runner so delivery, queueing and busy answers are those of
// every prompt.
func (c *Core) submitPrompt(ctx context.Context, sess session.Session, req PromptRequest) (PromptAccepted, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return PromptAccepted{}, invalid("body.text", "too_short")
	}
	cfg := c.cfg()
	name := req.Agent
	if name == "" {
		name = sess.Agent
	}
	ag, err := agent.Resolve(cfg, name)
	if err != nil {
		return PromptAccepted{}, err
	}
	// An invalid effort answers 400 before anything is stored.
	effort, err := c.promptEffort(sess, req.Model, ag, req.ReasoningEffort)
	if err != nil {
		return PromptAccepted{}, err
	}
	// Unknown names answer 400 before anything is stored.
	var bodies []agent.SkillBody
	if len(req.Skills) > 0 {
		enabled := map[string]skill.Info{}
		for _, s := range skill.Enabled(c.skillResult(), cfg.DisabledSkills) {
			enabled[s.Name] = s
		}
		for i, n := range req.Skills {
			s, found := enabled[n]
			if !found {
				return PromptAccepted{}, invalid(fmt.Sprintf("body.skills[%d]", i), "unknown_skill")
			}
			bodies = append(bodies, agent.SkillBody{Name: s.Name, Body: s.Content})
		}
	}
	if len(req.Agents) > 0 {
		subs := map[string]bool{}
		for _, a := range agent.Subagents(cfg) {
			subs[a.Name] = true
		}
		for i, n := range req.Agents {
			if !subs[n] {
				return PromptAccepted{}, invalid(fmt.Sprintf("body.agents[%d]", i), "unknown_agent")
			}
		}
	}
	var parts []session.Part
	if len(req.Files) > 0 {
		if parts, err = c.resolveFileRefs(ctx, sess, req.Files); err != nil {
			return PromptAccepted{}, err
		}
	}
	// A model named in the prompt is a model switch: it is checked and stored
	// on the session. Without one the model is resolved before each step.
	if req.Model != nil && req.Model.ProviderID != "" && req.Model.ModelID != "" {
		if err := c.checkProvider(req.Model.ProviderID, req.Model.ModelID); err != nil {
			return PromptAccepted{}, err
		}
		if sess.Model == nil || *sess.Model != *req.Model {
			if sess, err = c.d.Store.SetSessionModel(ctx, sess.ID, req.Model); err != nil {
				return PromptAccepted{}, err
			}
		}
	}
	in := agent.PromptInput{
		Text: agent.ComposePrompt(text, bodies, req.Agents), Agent: ag,
		Resolve:     agent.TurnResolve(c.resolver(), c.d.Store, sess.ID, ag.Model),
		Attachments: parts,
		Reasoning:   effort,
	}
	if len(req.Skills)+len(req.Agents)+len(req.Files) > 0 {
		// The refs are kept on the Inbox item for a queued prompt; the
		// attachments above already travel with the in-memory input.
		refs, err := json.Marshal(promptRefs{Skills: req.Skills, Agents: req.Agents, Files: req.Files})
		if err != nil {
			return PromptAccepted{}, err
		}
		in.Refs = refs
	}
	// Every prompt is stored in the Inbox; while a turn runs it waits there
	// and no turn id is returned. Submit commits a staged revert first.
	info, err := c.runner(sess.ID).Submit(ctx, in, req.Delivery)
	if err != nil {
		return PromptAccepted{}, err
	}
	return PromptAccepted{InboxID: info.InboxID, MessageID: info.MessageID, TurnID: info.TurnID}, nil
}

// promptEffort validates and resolves the effort of a prompt (Req 2.3–2.5).
// A present value that is not exactly one of off/none/minimal/low/medium/high/xhigh/max answers 400 before
// anything is stored. The capability check uses the model the turn would
// run on, with a model switch of the same request applied to a copy of the
// session; agent.RecordEffort then gives the value to record. A model that
// does not resolve counts as not capable, and the turn reports the error.
func (c *Core) promptEffort(sess session.Session, model *session.ModelRef, ag agent.Agent, raw *string) (provider.Effort, error) {
	requested := provider.EffortNone
	if raw != nil {
		e, valid := provider.ParseEffort(*raw)
		if !valid {
			return provider.EffortNone, invalid("body.reasoning_effort", "must be one of off, none, minimal, low, medium, high, xhigh, max")
		}
		requested = e
	}
	if model != nil && model.ProviderID != "" && model.ModelID != "" {
		m := *model
		sess.Model = &m
	}
	res := c.resolver()
	capable := false
	if ch, err := res.Turn(sess.Model, ag.Model); err == nil {
		capable = res.SupportsReasoning(ch.ProviderID, ch.ModelID)
	}
	return agent.RecordEffort(requested, capable), nil
}

// resolveFileRefs turns each File_Ref into one attachment part, in order.
// A path outside the session folders answers 403, an unknown upload 404 and
// an unreadable MCP resource 400.
func (c *Core) resolveFileRefs(ctx context.Context, sess session.Session, refs []FileRef) ([]session.Part, error) {
	var paths *tool.Paths
	out := make([]session.Part, 0, len(refs))
	for i, ref := range refs {
		field := fmt.Sprintf("body.files[%d]", i)
		var a agent.AttachmentData
		switch ref.Kind {
		case FileRefPath:
			if ref.Path == "" {
				return nil, invalid(field+".path", "required")
			}
			if paths == nil {
				p, err := c.resolveSessionRoot(sess)
				if err != nil {
					return nil, err
				}
				paths = p
			}
			abs, err := resolveRefPath(paths, ref.Path)
			if err != nil {
				return nil, err
			}
			if a, err = fileAttachment(abs, filepath.Base(abs)); err != nil {
				return nil, err
			}
		case FileRefUpload:
			up, err := c.lookupUpload(sess.ID, ref.UploadID)
			if err != nil {
				return nil, err
			}
			if a, err = fileAttachment(up.Path, up.Name); err != nil {
				return nil, err
			}
			a.UploadID = up.ID
			if up.Mime != "" {
				a.Mime = up.Mime
			}
		case FileRefMCP:
			if ref.Server == "" || ref.URI == "" {
				return nil, invalid(field+".uri", "required")
			}
			if c.d.MCP == nil {
				return nil, invalid(field+".server", "unknown_server")
			}
			content, mime, err := c.d.MCP.ReadResource(ctx, ref.Server, ref.URI)
			if err != nil {
				return nil, &ValidationError{Message: field + ": resource could not be read",
					Fields: []FieldError{{Path: field + ".uri", Reason: "read_failed"}}}
			}
			// A text attachment reaches the model through agent.InlineText.
			a = agent.AttachmentData{Name: ref.URI, Mime: mime, Kind: agent.AttachmentText, Text: content}
		default:
			return nil, invalid(field+".kind", "unknown_kind")
		}
		if ref.Name != "" {
			a.Name = ref.Name
		}
		data, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		out = append(out, session.Part{ID: session.NewPartID(), Type: session.PartAttachment, Data: data})
	}
	return out, nil
}

// resolveRefPath resolves a File_Ref path with paths: 403 when it is not
// accessible or lies outside the session folders, 404 when it is missing.
func resolveRefPath(paths *tool.Paths, p string) (string, error) {
	if strings.IndexByte(p, 0) >= 0 {
		return "", &codedError{code: CodeForbidden, message: "path is not accessible"}
	}
	abs, outside, err := paths.Resolve(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", &codedError{code: CodeNotFound, message: "file not found"}
		}
		return "", &codedError{code: CodeForbidden, message: "path is not accessible"}
	}
	if outside {
		return "", &codedError{code: CodeForbidden, message: "path is outside the session folder"}
	}
	return abs, nil
}

// fileAttachment classifies the regular file abs as an image, text or other
// attachment. Images and small text files are read now; a large text file is
// read by path when the request is built.
func fileAttachment(abs, name string) (agent.AttachmentData, error) {
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return agent.AttachmentData{}, &codedError{code: CodeNotFound, message: "file not found"}
	}
	f, err := os.Open(abs)
	if err != nil {
		return agent.AttachmentData{}, &codedError{code: CodeNotFound, message: "file not found"}
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, promptFileMaxBytes+1))
	if err != nil {
		return agent.AttachmentData{}, err
	}
	a := agent.AttachmentData{Name: name, Path: abs, Mime: http.DetectContentType(buf)}
	switch {
	case isModelImage(a.Mime):
		a.Kind = agent.AttachmentImage
		if len(buf) <= promptFileMaxBytes {
			a.Data = base64.StdEncoding.EncodeToString(buf)
		}
	case !strings.ContainsRune(string(buf[:min(len(buf), sessionFileSniffBytes)]), 0):
		a.Kind = agent.AttachmentText
		if len(buf) <= promptFileMaxBytes {
			a.Text = string(buf)
		}
	}
	return a, nil
}

// isModelImage reports an image type the providers accept.
func isModelImage(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// storedUpload is an uploaded file of a session.
type storedUpload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	Kind string `json:"kind,omitempty"`
	// Path is the file on disk, <uploads>/<session_id>/<upload_id>.
	Path string `json:"-"`
}

// uploadMetaSuffix names the metadata file stored next to an upload.
const uploadMetaSuffix = ".json"

// uploadPath returns <uploads>/<session_id>/<upload_id>. The client name is
// never part of it. ok is false for an id that is not a single plain path
// segment or when uploads are off.
func (c *Core) uploadPath(sessionID, id string) (string, bool) {
	if c.d.UploadDir == "" || !plainSegment(sessionID) || !plainSegment(id) || strings.HasSuffix(id, uploadMetaSuffix) {
		return "", false
	}
	return filepath.Join(c.d.UploadDir, sessionID, id), true
}

// plainSegment reports a non-empty single path segment of letters, digits,
// '_' and '-' (the shape of generated ids).
func plainSegment(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return s != "." && s != ".."
}

// lookupUpload finds an upload of the session; 404 when the session has no
// upload with that id. The metadata file <id>.json (written by
// session.upload) supplies the client name and type; without it the id is
// the name.
func (c *Core) lookupUpload(sessionID, id string) (storedUpload, error) {
	notFound := &codedError{code: CodeNotFound, message: "upload not found"}
	p, ok := c.uploadPath(sessionID, id)
	if !ok {
		return storedUpload{}, notFound
	}
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return storedUpload{}, notFound
	}
	up := storedUpload{ID: id, Name: id}
	if b, err := os.ReadFile(p + uploadMetaSuffix); err == nil {
		_ = json.Unmarshal(b, &up)
	}
	up.ID, up.Path = id, p
	if up.Name == "" {
		up.Name = id
	}
	return up, nil
}

// fileRefEnum sets the kinds of the File_Refs of a prompt request schema.
func fileRefEnum(s *jsonschema.Schema) {
	if f := s.Properties["files"]; f != nil && f.Items != nil {
		if k := f.Items.Properties["kind"]; k != nil {
			k.Enum = []any{FileRefPath, FileRefUpload, FileRefMCP}
		}
	}
}

// resolvePromptRefs re-resolves the stored refs of a queued prompt when its
// in-memory input is gone. Skill bodies and agent names are already part of
// the stored text, so only the File_Refs are resolved again, the same way
// submitPrompt resolves them.
func (c *Core) resolvePromptRefs(ctx context.Context, sessionID string, raw json.RawMessage) ([]session.Part, error) {
	var refs promptRefs
	if err := json.Unmarshal(raw, &refs); err != nil {
		return nil, err
	}
	if len(refs.Files) == 0 {
		return nil, nil
	}
	sess, err := c.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return c.resolveFileRefs(ctx, sess, refs.Files)
}
