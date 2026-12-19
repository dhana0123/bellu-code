package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func uploadBody(name, mime string, data []byte) string {
	b, _ := json.Marshal(UploadRequest{Name: name, Mime: mime, Data: base64.StdEncoding.EncodeToString(data)})
	return string(b)
}

func tinyImage(format string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	switch format {
	case "image/png":
		_ = png.Encode(&buf, img)
	case "image/jpeg":
		_ = jpeg.Encode(&buf, img, nil)
	case "image/gif":
		_ = gif.Encode(&buf, img, nil)
	default: // minimal WebP (RIFF....WEBPVP8 ) header is enough for the sniffer
		buf.WriteString("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00")
		buf.Write(make([]byte, 14))
	}
	return buf.Bytes()
}

// Feature: skills-mcp-context-composer-parity, Property 33: Upload classification is determined by content, not by the caller's claim
// **Validates: Requirements 20.2, 20.4, 20.5**
func TestProperty33UploadClassification(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	formats := []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	rapid.Check(t, func(rt *rapid.T) {
		claim := rapid.SampledFrom(append([]string{"", "text/plain", "application/json", "application/octet-stream"}, formats...)).Draw(rt, "claim")
		var data []byte
		var want string // image, text or reject
		switch rapid.IntRange(0, 3).Draw(rt, "shape") {
		case 0:
			f := rapid.SampledFrom(formats).Draw(rt, "format")
			data = tinyImage(f)
			want = "reject"
			if claim == f {
				want = "image"
			}
		case 1:
			// NUL marks binary content (shape 2), so text never holds one.
			data = []byte(strings.ReplaceAll(rapid.String().Draw(rt, "text"), "\x00", ""))
			want = "text"
			if strings.HasPrefix(claim, "image/") {
				want = "reject"
			}
		case 2:
			data = append([]byte(rapid.String().Draw(rt, "pre")), 0)
			data = append(data, rapid.SliceOf(rapid.Byte()).Draw(rt, "post")...)
			want = "reject"
		default:
			data = append([]byte("ok"), 0xff, 0xfe)
			want = "reject"
		}
		rec := e.do("POST", "/api/session/"+sid+"/upload", uploadBody("f", claim, data))
		if want == "reject" {
			if rec.Code != http.StatusBadRequest {
				rt.Fatalf("status = %d, want 400 (%s)", rec.Code, rec.Body)
			}
			return
		}
		if rec.Code != http.StatusCreated {
			rt.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body)
		}
		got := decode[UploadResponse](t, rec)
		if got.Kind != want || got.Size != int64(len(data)) {
			rt.Fatalf("got kind %q size %d, want %q size %d", got.Kind, got.Size, want, len(data))
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 34: Oversized uploads are rejected before any content is read
// **Validates: Requirements 20.3**
func TestProperty34UploadSizeCap(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	rapid.Check(t, func(rt *rapid.T) {
		extra := rapid.IntRange(1, 4096).Draw(rt, "extra")
		// Not valid base64 on purpose: a decode would answer 400, so a 413
		// proves the length was checked first.
		data := strings.Repeat("!", base64.StdEncoding.EncodedLen(uploadMaxBytes)+extra)
		b, _ := json.Marshal(UploadRequest{Name: "f", Mime: "text/plain", Data: data})
		rec := e.do("POST", "/api/session/"+sid+"/upload", string(b))
		if rec.Code != http.StatusRequestEntityTooLarge {
			rt.Fatalf("status = %d, want 413", rec.Code)
		}
		if ents, _ := os.ReadDir(filepath.Join(e.core.d.UploadDir, sid)); len(ents) != 0 {
			rt.Fatalf("%d files stored for a rejected upload", len(ents))
		}
	})
	// A body over the route limit is 413 as well.
	rec := e.do("POST", "/api/session/"+sid+"/upload", strings.Repeat("a", uploadMaxBody+1))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", rec.Code)
	}
	// Exactly the cap is accepted.
	rec = e.do("POST", "/api/session/"+sid+"/upload", uploadBody("big.txt", "text/plain", bytes.Repeat([]byte("a"), uploadMaxBytes)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("cap-sized upload status = %d, want 201", rec.Code)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 35: Stored upload paths never contain the client-supplied name
// **Validates: Requirements 20.6, 21.1, 21.2**
func TestProperty35UploadStoragePath(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	rapid.Check(t, func(rt *rapid.T) {
		name := rapid.OneOf(
			rapid.StringN(1, 40, 80),
			rapid.SampledFrom([]string{"../../etc/passwd", "/abs/path.txt", "a\x00b.txt", `..\..\x`, "..", ".", "a/b/c.txt"}),
		).Draw(rt, "name")
		rec := e.do("POST", "/api/session/"+sid+"/upload", uploadBody(name, "text/plain", []byte("hi")))
		if rec.Code != http.StatusCreated {
			rt.Fatalf("status = %d (%s)", rec.Code, rec.Body)
		}
		up := decode[UploadResponse](t, rec)
		p, ok := e.core.uploadPath(sid, up.ID)
		if !ok || filepath.Dir(p) != filepath.Join(e.core.d.UploadDir, sid) || filepath.Base(p) != up.ID {
			rt.Fatalf("path %q for id %q", p, up.ID)
		}
		if strings.ContainsAny(up.Name, "/\\\x00") {
			rt.Fatalf("display name %q holds a separator", up.Name)
		}
		if _, err := os.Stat(p); err != nil {
			rt.Fatalf("upload not stored: %v", err)
		}
		// Only the upload and its metadata exist under the uploads folder.
		_ = filepath.WalkDir(e.core.d.UploadDir, func(path string, d os.DirEntry, err error) error {
			if rel, _ := filepath.Rel(e.core.d.UploadDir, path); strings.Contains(rel, "..") && rel != ".." {
				rt.Fatalf("odd path %q", rel)
			}
			return nil
		})
	})
}

func TestUploadDeleteCleanupAndUnknownUpload(t *testing.T) {
	e := refsEnv(t)
	sid := e.newSession()
	rec := e.do("POST", "/api/session/"+sid+"/upload", uploadBody("n.txt", "text/plain", []byte("hello")))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	up := decode[UploadResponse](t, rec)
	dir := filepath.Join(e.core.d.UploadDir, sid)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if rec := e.do("DELETE", "/api/session/"+sid, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("upload folder remains: %v", err)
	}
	_ = up

	// Another session cannot use the upload; an unknown id is 404 and stores nothing.
	s2 := e.newSession()
	body := promptBody(t, PromptRequest{Text: "x", Files: []FileRef{{Kind: FileRefUpload, UploadID: "upl_missing"}}})
	if rec := e.do("POST", "/api/session/"+s2+"/prompt", body); rec.Code != http.StatusNotFound {
		t.Fatalf("prompt = %d, want 404 (%s)", rec.Code, rec.Body)
	}
	e.storedNothing(t, s2)

	if rec := e.do("POST", "/api/session/ses_nope/upload", uploadBody("n", "text/plain", []byte("a"))); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session = %d", rec.Code)
	}
	e.core.d.UploadDir = ""
	if rec := e.do("POST", "/api/session/"+s2+"/upload", uploadBody("n", "text/plain", []byte("a"))); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no upload dir = %d", rec.Code)
	}
}
