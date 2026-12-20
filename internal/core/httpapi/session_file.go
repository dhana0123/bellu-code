package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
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
// the file viewer. A path outside those folders, including through symbolic
// links or "..", answers 403 unless the session's own read, write or edit
// tool completed a call on that file (the user allowed it then), so a file
// the agent changed outside the folder can still be shown.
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
	paths, err := c.resolveSessionRoot(sess)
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
		touched, err := c.sessionTouched(r, sess.ID, paths.Root(), abs)
		if err != nil {
			return err
		}
		if !touched {
			return &codedError{code: CodeForbidden, message: "path is outside the session folder"}
		}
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

// fileTools are the tools whose completed calls let the viewer open a path
// outside the session folder.
var fileTools = map[string]bool{"read": true, "write": true, "edit": true}

// sessionTouched reports whether a read, write or edit call of the session
// completed on abs. Relative call paths are taken from root; both sides are
// compared with symbolic links resolved.
func (c *Core) sessionTouched(r *http.Request, sessionID, root, abs string) (bool, error) {
	msgs, err := c.d.Store.Messages(r.Context(), sessionID)
	if err != nil {
		return false, err
	}
	want := realPath(abs)
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type != "tool" {
				continue
			}
			var d struct {
				Tool   string `json:"tool"`
				Status string `json:"status"`
				Input  struct {
					Path string `json:"path"`
				} `json:"input"`
			}
			if json.Unmarshal(part.Data, &d) != nil || !fileTools[d.Tool] || d.Status != "completed" || d.Input.Path == "" {
				continue
			}
			p := d.Input.Path
			if !filepath.IsAbs(p) {
				p = filepath.Join(root, p)
			}
			if realPath(p) == want {
				return true, nil
			}
		}
	}
	return false, nil
}

// realPath is p cleaned, with symbolic links resolved when it exists.
func realPath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
