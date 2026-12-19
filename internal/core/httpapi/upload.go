package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

const (
	// uploadMaxBytes is the Attachment_Cap: the most decoded bytes of one upload.
	uploadMaxBytes = 10 << 20
	// uploadMaxBody is the request body limit of session.upload: the base64
	// form of the cap plus room for the JSON around it.
	uploadMaxBody = 14 << 20
	// uploadSniffBytes is the part of a text upload that must hold no NUL byte.
	uploadSniffBytes = 8 << 10

	UploadKindImage = "image"
	UploadKindText  = "text"
)

// UploadRequest is the body of POST /api/session/{id}/upload.
type UploadRequest struct {
	Name string `json:"name" description:"Client file name, kept for display only"`
	Mime string `json:"mime" description:"Type claimed by the client"`
	Data string `json:"data" description:"File content, base64"`
}

// UploadResponse describes a stored upload.
type UploadResponse struct {
	ID   string `json:"id" description:"Upload id, used as upload_id of a prompt file"`
	Size int64  `json:"size" description:"Decoded size in bytes"`
	Kind string `json:"kind" description:"image or text"`
	Mime string `json:"mime" description:"Type of the content"`
	Name string `json:"name" description:"Display name"`
}

func init() {
	declare(contract.Op{ID: "session.upload", Method: "POST", Path: "/api/session/{id}/upload", Request: UploadRequest{},
		Response: map[int]any{201: UploadResponse{}}, Errors: []int{400, 404, 413, 503}, MaxBody: uploadMaxBody})
}

// sessionUpload stores one attachment of a session as
// <uploads>/<session_id>/<generated_id>. The client name never takes part in
// the path.
func (c *Core) sessionUpload(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[UploadRequest](r)
	if err != nil {
		return err
	}
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if c.d.UploadDir == "" {
		return &codedError{code: CodeUnavailable, message: "uploads are not available"}
	}
	// The bound is checked on the encoded length, before anything is decoded.
	if len(req.Data) > base64.StdEncoding.EncodedLen(uploadMaxBytes) {
		return &codedError{code: CodePayloadTooLarge, message: "upload is larger than 10 MiB"}
	}
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		return invalid("body.data", "invalid_base64")
	}
	if len(data) > uploadMaxBytes {
		return &codedError{code: CodePayloadTooLarge, message: "upload is larger than 10 MiB"}
	}
	kind, mt, err := classifyUpload(data, req.Mime)
	if err != nil {
		return err
	}
	id, err := newUploadID()
	if err != nil {
		return err
	}
	p, valid := c.uploadPath(sess.ID, id)
	if !valid {
		return &codedError{code: CodeUnavailable, message: "uploads are not available"}
	}
	name := cleanUploadName(req.Name, id)
	meta, err := json.Marshal(storedUpload{ID: id, Name: name, Mime: mt, Kind: kind})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(p+uploadMetaSuffix, meta, 0o600); err != nil {
		_ = os.Remove(p)
		return err
	}
	return ok(w, http.StatusCreated, UploadResponse{ID: id, Size: int64(len(data)), Kind: kind, Mime: mt, Name: name})
}

// classifyUpload decides the kind from the bytes. A claimed image type must
// match the sniffed one; anything that is neither a supported image nor
// UTF-8 text is rejected.
func classifyUpload(data []byte, claimed string) (kind, mt string, err error) {
	claim := ""
	if m, _, perr := mime.ParseMediaType(claimed); perr == nil {
		claim = m
	}
	sniffed := ""
	if len(data) > 0 {
		sniffed, _, _ = mime.ParseMediaType(http.DetectContentType(data))
	}
	switch sniffed {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		if claim != sniffed {
			return "", "", invalid("body.mime", "mime_mismatch")
		}
		return UploadKindImage, sniffed, nil
	}
	if strings.HasPrefix(claim, "image/") {
		return "", "", invalid("body.mime", "mime_mismatch")
	}
	head := data
	if len(head) > uploadSniffBytes {
		head = head[:uploadSniffBytes]
	}
	for _, b := range head {
		if b == 0 {
			return "", "", invalid("body.data", "unsupported_content")
		}
	}
	if !utf8.Valid(data) {
		return "", "", invalid("body.data", "unsupported_content")
	}
	if claim == "" {
		claim = "text/plain"
	}
	return UploadKindText, claim, nil
}

// newUploadID returns "upl_" and 16 random bytes in hex.
func newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "upl_" + hex.EncodeToString(b[:]), nil
}

// cleanUploadName reduces a client name to its base name for display.
func cleanUploadName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	if name == "." || name == ".." || name == "/" || name == "" {
		return fallback
	}
	return name
}

// removeUploads deletes the uploads of a deleted session.
func (c *Core) removeUploads(sessionID string) {
	if c.d.UploadDir == "" || !plainSegment(sessionID) {
		return
	}
	_ = os.RemoveAll(filepath.Join(c.d.UploadDir, sessionID))
}
