package timeline

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// RowAttachment is the kind of the rows of an `attachment` or `file` part: a
// chip line with the name, the MIME type and the size, like the chips of the
// Composer (Requirements 22.18 to 22.20).
const RowAttachment RowKind = "attachment"

// Attachment is what the chip line of an `attachment` or `file` part shows.
type Attachment struct {
	Name string
	Mime string
	// Size is the byte size, -1 when unknown (the chip then shows no size).
	Size int64
}

// Image reports whether the attachment is an image, which a click opens in the
// Media_Gallery.
func (a Attachment) Image() bool { return strings.HasPrefix(a.Mime, "image/") }

// AttachmentOf reads an `attachment` or `file` part. The data may carry name or
// filename, mime, path, url or source, text, and data (a data: address or a
// base64 body). The size is the length of the inline body or text, else the
// size of the local file when it exists, else -1. It reports false for another
// part type or data that is not JSON.
func AttachmentOf(p wire.Part) (Attachment, bool) {
	if p.Type != "attachment" && p.Type != "file" {
		return Attachment{}, false
	}
	var d struct {
		Mime     string `json:"mime"`
		Filename string `json:"filename"`
		Name     string `json:"name"`
		Path     string `json:"path"`
		URL      string `json:"url"`
		Source   string `json:"source"`
		Data     string `json:"data"`
		Text     string `json:"text"`
		UploadID string `json:"upload_id"`
	}
	if json.Unmarshal(p.Data, &d) != nil {
		return Attachment{}, false
	}
	a := Attachment{Name: d.Filename, Mime: d.Mime, Size: -1}
	if a.Name == "" {
		a.Name = d.Name
	}
	ref := d.Path
	if ref == "" {
		ref = d.Source
	}
	if ref == "" {
		ref = d.URL
	}
	body := d.Data
	if strings.HasPrefix(ref, "data:") {
		body, ref = ref, ""
	}
	switch {
	case body != "":
		if n := inlineSize(body); n >= 0 {
			a.Size = n
		}
	case d.Text != "":
		a.Size = int64(len(d.Text))
	case ref != "" && !strings.Contains(ref, "://") || strings.HasPrefix(ref, "file://"):
		if fi, err := os.Stat(strings.TrimPrefix(ref, "file://")); err == nil && fi.Mode().IsRegular() {
			a.Size = fi.Size()
		}
	}
	if a.Name == "" {
		a.Name = strings.TrimPrefix(ref, "file://")
	}
	if a.Name == "" {
		a.Name = d.UploadID
	}
	if a.Name == "" {
		a.Name = "attachment"
	}
	return a, true
}

// inlineSize is the decoded length of a data: address or base64 body, -1 when it
// does not decode.
func inlineSize(s string) int64 {
	if _, b64, ok := strings.Cut(s, ";base64,"); ok && strings.HasPrefix(s, "data:") {
		s = b64
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return -1
	}
	return int64(len(b))
}

func attachmentSize(n int64) string {
	switch {
	case n < 1024:
		return strconv.FormatInt(n, 10) + " B"
	case n < 1024*1024:
		return strconv.FormatFloat(float64(n)/1024, 'f', 1, 64) + " KB"
	default:
		return strconv.FormatFloat(float64(n)/(1024*1024), 'f', 1, 64) + " MB"
	}
}

// RenderAttachment draws the chip line of an attachment at width: the tag
// (`image`, `file` or `dir`) in the `primary` token, the name in `text-strong`
// and the MIME type and size in `text-weak`. The name is cut first when the line
// is too wide.
func RenderAttachment(a Attachment, width int, prof theme.Profile) []string {
	if width < 1 {
		return nil
	}
	tag := "file"
	switch {
	case a.Image():
		tag = "image"
	case a.Mime == "application/x-directory":
		tag = "dir"
	}
	mime := a.Mime
	if mime == "" {
		mime = "unknown type"
	}
	meta := mime
	if a.Size >= 0 {
		meta += " · " + attachmentSize(a.Size)
	}
	const indent = "  "
	head := indent + "[" + tag + "] "
	tail := " · " + meta
	room := width - render.Width(head) - render.Width(tail)
	if room < 1 {
		// Too narrow for the details: keep the tag and as much of the name as fits.
		room, tail = max(width-render.Width(head), 0), ""
	}
	pt := painter{p: prof}
	line := indent + pt.paint(style{tok: "primary", bold: true}, "["+tag+"]") + " " +
		pt.paint(style{tok: "text-strong"}, render.Truncate(a.Name, room)) +
		pt.paint(style{tok: "text-weak"}, tail)
	return []string{render.Truncate(line, width)}
}

func init() {
	RegisterRowRenderer(RowAttachment, func(row Row, ctx RowRenderCtx) []string {
		if len(row.Parts) == 0 {
			return nil
		}
		a, ok := AttachmentOf(row.Parts[0])
		if !ok {
			return []string{render.Truncate("  [file] "+row.TypeName, ctx.Width)}
		}
		return RenderAttachment(a, ctx.Width, ctx.Profile)
	})
}
