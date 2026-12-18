package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/dhana0123/bellu-code/internal/core/artifact"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// ArtifactListQuery filters GET /api/artifact.
type ArtifactListQuery struct {
	SessionID string `json:"session_id" jsonschema:"Session whose artifacts are listed"`
}

// ArtifactFileQuery names the file of GET /api/artifact/{id}/file.
type ArtifactFileQuery struct {
	Path string `json:"path" jsonschema:"Path of the file inside the artifact"`
}

// ArtifactFile is the content of one artifact file.
type ArtifactFile struct {
	Path        string `json:"path"`
	ContentType string `json:"content_type"`
	Content     string `json:"content" jsonschema:"The text, or base64 when encoding is base64"`
	Encoding    string `json:"encoding,omitempty" jsonschema:"base64 for a binary file"`
}

// ArtifactPreview is what the artifact panel renders: for an HTML entry,
// the page with the artifact's other files inlined as data: URLs, shown in
// a sandboxed frame; otherwise the entry file as it is.
type ArtifactPreview struct {
	Entry       string `json:"entry"`
	ContentType string `json:"content_type"`
	Content     string `json:"content" jsonschema:"The entry, or base64 when encoding is base64 (an image)"`
	Encoding    string `json:"encoding,omitempty" jsonschema:"base64 for a binary entry"`
	Version     int    `json:"version"`
}

func init() {
	declare(
		contract.Op{ID: "artifact.list", Method: "GET", Path: "/api/artifact", Query: ArtifactListQuery{},
			Response: map[int]any{200: DataList[session.Artifact]{}}, Errors: []int{400, 404}},
		contract.Op{ID: "artifact.get", Method: "GET", Path: "/api/artifact/{id}",
			Response: map[int]any{200: session.Artifact{}}, Errors: []int{404}},
		contract.Op{ID: "artifact.file", Method: "GET", Path: "/api/artifact/{id}/file", Query: ArtifactFileQuery{},
			Response: map[int]any{200: ArtifactFile{}}, Errors: []int{400, 404}},
		contract.Op{ID: "artifact.preview", Method: "GET", Path: "/api/artifact/{id}/preview",
			Response: map[int]any{200: ArtifactPreview{}}, Errors: []int{404}},
		contract.Op{ID: "artifact.delete", Method: "DELETE", Path: "/api/artifact/{id}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

var _ tool.ArtifactHost = (*Core)(nil)

func artifactError(err error) error {
	switch {
	case errors.Is(err, artifact.ErrInvalid):
		return &ValidationError{Message: err.Error(), Fields: []FieldError{{Path: "body", Reason: "invalid"}}}
	case errors.Is(err, artifact.ErrNotFound):
		return &codedError{code: CodeNotFound, message: err.Error()}
	}
	return err
}

func (c *Core) artifacts() (*artifact.Manager, error) {
	if c.d.Artifacts == nil {
		return nil, &codedError{code: CodeNotFound, message: "artifacts are not available on this server"}
	}
	return c.d.Artifacts, nil
}

// artifactOf returns artifact id when it belongs to sessionID ("" skips the check).
func (c *Core) artifactOf(ctx context.Context, sessionID, id string) (*artifact.Manager, session.Artifact, error) {
	m, err := c.artifacts()
	if err != nil {
		return nil, session.Artifact{}, err
	}
	a, err := c.d.Store.GetArtifact(ctx, id)
	if err != nil {
		return nil, a, err
	}
	if sessionID != "" && a.SessionID != sessionID {
		return nil, session.Artifact{}, session.ErrNotFound
	}
	return m, a, nil
}

// CreateArtifact makes an artifact of sessionID.
func (c *Core) CreateArtifact(ctx context.Context, sessionID string, in tool.ArtifactInput) (session.Artifact, error) {
	m, err := c.artifacts()
	if err != nil {
		return session.Artifact{}, err
	}
	binary, err := c.copyIn(ctx, sessionID, in.Binary, in.Copy)
	if err != nil {
		return session.Artifact{}, err
	}
	a, err := m.Create(ctx, sessionID, artifact.Input{Title: in.Title, Entry: in.Entry, Files: in.Files, Binary: binary})
	return a, artifactError(err)
}

// copyIn reads the project files of copy (artifact path to path in the
// session's folder) and adds them, base64-encoded, to binary. Each read is
// checked under the read tool's permission rules; files outside the project
// are refused.
func (c *Core) copyIn(ctx context.Context, sessionID string, binary, copy map[string]string) (map[string]string, error) {
	if len(copy) == 0 {
		return binary, nil
	}
	sess, err := c.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	root := c.d.ProjectDir
	if sess.Directory != "" {
		root = sess.Directory
	}
	paths, err := tool.NewPaths(root, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(binary)+len(copy))
	for k, v := range binary {
		out[k] = v
	}
	for dst, src := range copy {
		if _, dup := out[dst]; dup {
			return nil, artifactError(fmt.Errorf("%w: file %q is given twice", artifact.ErrInvalid, dst))
		}
		abs, outside, err := paths.Resolve(src)
		if err != nil || outside {
			return nil, artifactError(fmt.Errorf("%w: %q is not a file of the project", artifact.ErrInvalid, src))
		}
		if c.d.Permissions != nil {
			v := c.d.Permissions.CheckVerdict(ctx, permission.Check{SessionID: sessionID, ProjectID: sess.ProjectID, Tool: "read", Target: abs})
			if v.Decision != permission.Allowed {
				return nil, &codedError{code: CodeConflict, message: "reading " + src + " was not allowed"}
			}
		}
		st, err := os.Stat(abs)
		if err != nil || !st.Mode().IsRegular() {
			return nil, artifactError(fmt.Errorf("%w: %q is not a file", artifact.ErrInvalid, src))
		}
		if st.Size() > artifact.MaxFileBytes {
			return nil, artifactError(fmt.Errorf("%w: %q is larger than %d bytes", artifact.ErrInvalid, src, artifact.MaxFileBytes))
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		out[dst] = base64.StdEncoding.EncodeToString(b)
	}
	return out, nil
}

// UpdateArtifact changes an artifact of sessionID.
func (c *Core) UpdateArtifact(ctx context.Context, sessionID, id string, ch tool.ArtifactChange) (session.Artifact, error) {
	m, _, err := c.artifactOf(ctx, sessionID, id)
	if err != nil {
		return session.Artifact{}, err
	}
	binary, err := c.copyIn(ctx, sessionID, ch.Binary, ch.Copy)
	if err != nil {
		return session.Artifact{}, err
	}
	a, err := m.Update(ctx, id, artifact.Change{Title: ch.Title, Entry: ch.Entry, Files: ch.Files, Binary: binary, Remove: ch.Remove})
	return a, artifactError(err)
}

// ListArtifacts returns the artifacts of a session.
func (c *Core) ListArtifacts(ctx context.Context, sessionID string) ([]session.Artifact, error) {
	if _, err := c.artifacts(); err != nil {
		return nil, err
	}
	if _, err := c.d.Store.GetSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return c.d.Store.ListArtifacts(ctx, sessionID)
}

// ReadArtifact returns one file of an artifact of sessionID: its text, or
// base64 when binary is set.
func (c *Core) ReadArtifact(ctx context.Context, sessionID, id, path string) (string, bool, error) {
	m, _, err := c.artifactOf(ctx, sessionID, id)
	if err != nil {
		return "", false, err
	}
	content, err := m.Read(ctx, id, path)
	if err != nil {
		return "", false, artifactError(err)
	}
	return content.Text(), content.Binary, nil
}

func (c *Core) artifactList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[ArtifactListQuery](r)
	if err != nil {
		return err
	}
	if q.SessionID == "" {
		return invalid("query.session_id", "required")
	}
	items, err := c.ListArtifacts(r.Context(), q.SessionID)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(items))
}

func (c *Core) artifactGet(w http.ResponseWriter, r *http.Request) error {
	_, a, err := c.artifactOf(r.Context(), "", r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, a)
}

func (c *Core) artifactFile(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[ArtifactFileQuery](r)
	if err != nil {
		return err
	}
	if q.Path == "" {
		return invalid("query.path", "required")
	}
	text, binary, err := c.ReadArtifact(r.Context(), "", r.PathValue("id"), q.Path)
	if err != nil {
		return err
	}
	out := ArtifactFile{Path: q.Path, ContentType: artifact.ContentType(q.Path), Content: text}
	if binary {
		out.Encoding = "base64"
	}
	return ok(w, http.StatusOK, out)
}

func (c *Core) artifactPreview(w http.ResponseWriter, r *http.Request) error {
	m, a, err := c.artifactOf(r.Context(), "", r.PathValue("id"))
	if err != nil {
		return err
	}
	pv, err := m.Preview(r.Context(), a.ID)
	if err != nil {
		return artifactError(err)
	}
	out := ArtifactPreview{Entry: pv.Entry, ContentType: pv.ContentType, Content: pv.Content, Version: a.Version}
	if pv.Binary {
		out.Encoding = "base64"
	}
	return ok(w, http.StatusOK, out)
}

func (c *Core) artifactDelete(w http.ResponseWriter, r *http.Request) error {
	m, a, err := c.artifactOf(r.Context(), "", r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := m.Delete(r.Context(), a.ID); err != nil {
		return artifactError(err)
	}
	return noContent(w)
}
