package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// ArtifactName is the tool name the model calls.
const ArtifactName = "artifact"

// ArtifactInput creates an artifact; ArtifactChange updates one.
type (
	// Files holds text, Binary base64 bytes, and Copy project files to copy
	// in (artifact path to project path).
	ArtifactInput struct {
		Title  string
		Entry  string
		Files  map[string]string
		Binary map[string]string
		Copy   map[string]string
	}
	ArtifactChange struct {
		Title  *string
		Entry  *string
		Files  map[string]string
		Binary map[string]string
		Copy   map[string]string
		Remove []string
	}
)

// ArtifactHost runs the artifact tool's actions for a session.
type ArtifactHost interface {
	CreateArtifact(ctx context.Context, sessionID string, in ArtifactInput) (session.Artifact, error)
	UpdateArtifact(ctx context.Context, sessionID, id string, ch ArtifactChange) (session.Artifact, error)
	ListArtifacts(ctx context.Context, sessionID string) ([]session.Artifact, error)
	// ReadArtifact returns a file's text, or base64 when binary is set.
	ReadArtifact(ctx context.Context, sessionID, id, path string) (text string, binary bool, err error)
}

// Artifact lets the agent make files the user looks at in the side panel.
type Artifact struct{ host ArtifactHost }

var _ Offerer = (*Artifact)(nil)

// NewArtifact builds the artifact tool on a host; nil keeps it off.
func NewArtifact(h ArtifactHost) *Artifact { return &Artifact{host: h} }

func (*Artifact) Name() string { return ArtifactName }

// Offered reports whether artifacts are available on this server.
func (a *Artifact) Offered() bool { return a.host != nil }

func (*Artifact) Description() string {
	return "Make files the user views in the artifact panel, outside the project: an HTML page (with its CSS, JS and images), " +
		"an SVG or PNG chart, a Markdown report.\n" +
		"- create: `title` and `files` ({path: text content}); `binary` takes base64 content ({\"chart.png\": \"iVBOR...\"}); " +
		"`copy` copies project files in ({\"chart.png\": \"out/chart.png\"}), for example an image a script rendered. " +
		"`entry` is the file shown first (default index.html). " +
		"An HTML entry runs in a sandboxed frame with no network access to the server; reference other files of the " +
		"artifact with relative paths.\n" +
		"- update: `id` with the `files` to write or replace, `remove` to delete files, and a new `title` or `entry`.\n" +
		"- list: this session's artifacts. read: one file (`id`, `path`).\n" +
		"Use it for things to look at; write project files with the file tools instead."
}

func (*Artifact) InputSchema() *jsonschema.Schema {
	str := func(d string) *jsonschema.Schema { return &jsonschema.Schema{Type: "string", Description: d} }
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"action": {Type: "string", Enum: []any{"create", "update", "list", "read"}, Description: "What to do"},
			"id":     str("Artifact id (update, read)"),
			"title":  str("Title (create, update)"),
			"entry":  str("File shown first (create, update)"),
			"files": {Type: "object", Description: "Text file contents by path (create, update)",
				AdditionalProperties: &jsonschema.Schema{Type: "string"}},
			"binary": {Type: "object", Description: "Base64 file contents by path (create, update)",
				AdditionalProperties: &jsonschema.Schema{Type: "string"}},
			"copy": {Type: "object", Description: "Project file to copy in, by artifact path (create, update)",
				AdditionalProperties: &jsonschema.Schema{Type: "string"}},
			"remove": {Type: "array", Items: &jsonschema.Schema{Type: "string"}, Description: "Paths to delete (update)"},
			"path":   str("File to read (read)"),
		},
		Required: []string{"action"},
	}
}

type artifactInput struct {
	Action string            `json:"action"`
	ID     string            `json:"id"`
	Title  *string           `json:"title"`
	Entry  *string           `json:"entry"`
	Files  map[string]string `json:"files"`
	Binary map[string]string `json:"binary"`
	Copy   map[string]string `json:"copy"`
	Remove []string          `json:"remove"`
	Path   string            `json:"path"`
}

// Target is the action.
func (*Artifact) Target(input json.RawMessage) (Target, error) {
	var in artifactInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetName, Value: in.Action}, nil
}

func describeArtifact(a session.Artifact) string {
	paths := make([]string, len(a.Files))
	for i, f := range a.Files {
		paths[i] = f.Path
	}
	return fmt.Sprintf("%s %q v%d, entry %s, files: %s", a.ID, a.Title, a.Version, a.Entry, strings.Join(paths, ", "))
}

func (t *Artifact) Run(ctx context.Context, call Call) (Result, error) {
	var in artifactInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if t.host == nil {
		return ErrorResult("artifacts are not available on this server"), nil
	}
	meta := func(a session.Artifact) map[string]any {
		return map[string]any{"artifact_id": a.ID, "version": a.Version, "title": a.Title}
	}
	switch in.Action {
	case "create":
		var title, entry string
		if in.Title != nil {
			title = *in.Title
		}
		if in.Entry != nil {
			entry = *in.Entry
		}
		a, err := t.host.CreateArtifact(ctx, call.SessionID, ArtifactInput{Title: title, Entry: entry, Files: in.Files, Binary: in.Binary, Copy: in.Copy})
		if err != nil {
			return ErrorResult("could not create the artifact: %v", err), nil
		}
		return Result{Text: "Created " + describeArtifact(a) + ". The user can open it in the artifact panel.", Metadata: meta(a)}, nil
	case "update":
		if in.ID == "" {
			return ErrorResult("update needs an id"), nil
		}
		a, err := t.host.UpdateArtifact(ctx, call.SessionID, in.ID, ArtifactChange{Title: in.Title, Entry: in.Entry, Files: in.Files, Binary: in.Binary, Copy: in.Copy, Remove: in.Remove})
		if err != nil {
			return ErrorResult("could not update the artifact: %v", err), nil
		}
		return Result{Text: "Updated " + describeArtifact(a) + ".", Metadata: meta(a)}, nil
	case "list":
		list, err := t.host.ListArtifacts(ctx, call.SessionID)
		if err != nil {
			return ErrorResult("could not list artifacts: %v", err), nil
		}
		if len(list) == 0 {
			return Result{Text: "This session has no artifacts."}, nil
		}
		lines := make([]string, len(list))
		for i, a := range list {
			lines[i] = describeArtifact(a)
		}
		return Result{Text: strings.Join(lines, "\n")}, nil
	case "read":
		if in.ID == "" || in.Path == "" {
			return ErrorResult("read needs an id and a path"), nil
		}
		text, binary, err := t.host.ReadArtifact(ctx, call.SessionID, in.ID, in.Path)
		if err != nil {
			return ErrorResult("could not read the file: %v", err), nil
		}
		if binary {
			return Result{Text: fmt.Sprintf("%s is a binary file of %d base64 characters; it is not shown.", in.Path, len(text))}, nil
		}
		return Result{Text: text}, nil
	}
	return ErrorResult("unknown action %q", in.Action), nil
}
