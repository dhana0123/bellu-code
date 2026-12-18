package httpapi

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

const (
	// sessionFileMaxBytes is the most content GET /api/session/{id}/file returns.
	sessionFileMaxBytes = 1 << 20
	// sessionFileSniffBytes is the prefix searched for a NUL byte.
	sessionFileSniffBytes = 8 << 10
)

// SessionFileQuery selects the file of GET /api/session/{id}/file.
type SessionFileQuery struct {
	Path string `json:"path" jsonschema:"required" description:"File path, absolute or relative to the session folder"`
}

// SessionFile is the response of GET /api/session/{id}/file.
type SessionFile struct {
	Content   string `json:"content" description:"File text, at most 1 MiB; empty for a binary file"`
	Size      int64  `json:"size" description:"File size in bytes"`
	Truncated bool   `json:"truncated" description:"True when the file is larger than 1 MiB and content holds only its start"`
	Binary    bool   `json:"binary" description:"True when a NUL byte occurs in the first 8 KiB"`
}

func init() {
	declare(contract.Op{ID: "session.file", Method: "GET", Path: "/api/session/{id}/file", Query: SessionFileQuery{},
		Response: map[int]any{200: SessionFile{}}, Errors: []int{400, 403, 404}})
}

// sessionFile reads a file of the session's folder (or an allowed folder) for
// the file viewer. Paths outside those folders, including through symbolic
// links or "..", answer 403.
func (c *Core) sessionFile(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[SessionFileQuery](r)
	if err != nil {
		return err
	}
	if q.Path == "" {
		return &ValidationError{Message: "path is required", Fields: []FieldError{{Path: "path", Reason: "required"}}}
	}
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	root := c.d.ProjectDir
	if sess.Directory != "" {
		root = sess.Directory
	}
	var allowed []string
	if p := c.d.Config.Current().Config.Paths; p != nil {
		allowed = p.Allowed
	}
	paths, err := tool.NewPaths(root, allowed)
	if err != nil {
		return err
	}
	abs, outside, err := paths.Resolve(q.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &codedError{code: CodeNotFound, message: "file not found"}
		}
		return &codedError{code: CodeForbidden, message: "path is not accessible"}
	}
	if outside {
		return &codedError{code: CodeForbidden, message: "path is outside the session folder"}
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return &codedError{code: CodeNotFound, message: "file not found"}
	}
	f, err := os.Open(abs)
	if err != nil {
		return &codedError{code: CodeNotFound, message: "file not found"}
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, sessionFileMaxBytes+1))
	if err != nil {
		return err
	}
	out := classifySessionFile(buf, st.Size(), sessionFileMaxBytes, sessionFileSniffBytes)
	return ok(w, http.StatusOK, out)
}

// classifySessionFile builds the response from buf, the first up to limit+1
// bytes of a file of the given size. A NUL byte in the first sniff bytes marks
// the file binary and leaves content empty; otherwise content is at most limit
// bytes and truncated reports that the file is longer.
func classifySessionFile(buf []byte, size int64, limit, sniff int) SessionFile {
	out := SessionFile{Size: size}
	if bytes.IndexByte(buf[:min(len(buf), sniff)], 0) >= 0 {
		out.Binary = true
		return out
	}
	if len(buf) > limit {
		buf, out.Truncated = buf[:limit], true
	}
	out.Content = string(buf)
	return out
}
