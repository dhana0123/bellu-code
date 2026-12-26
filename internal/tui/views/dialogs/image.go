package dialogs

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// KindImage is the dialog kind of the image preview. Arguments: session_id and
// message_id (the newest message with an image when omitted).
const KindImage store.DialogKind = "image"

// EffLoadImage asks the app to load the bytes of one image (args: session_id,
// index, ref, name). The result is ImageLoaded.
const EffLoadImage store.EffectKind = "dlg_load_image"

// ImageItem is one image attachment of a message.
type ImageItem struct {
	Name string
	Mime string
	Ref  string // path or Core file path; "" for inline data
	Data []byte // loaded bytes, nil until loaded
	// Partial is true when the image could not be fetched through the Core and
	// only a local path (or nothing) was available.
	Partial bool
	Err     string
	Loading bool
}

// ImageLoaded is the result of EffLoadImage.
type ImageLoaded struct {
	dlgMsg
	Index   int
	Data    []byte
	Partial bool
	Err     string
}

// ImageItems lists the file and attachment parts with an image/* mime type of a message. Part
// data may carry mime, filename or name, and path, url or source. A data: URL
// is decoded in place. When messageID is empty the newest message that has an
// image is used.
func ImageItems(st store.State, sessionID, messageID string) []ImageItem {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return nil
	}
	if messageID == "" {
		for i := len(ss.Order) - 1; i >= 0; i-- {
			if len(imagesOf(ss.Messages[ss.Order[i]])) > 0 {
				messageID = ss.Order[i]
				break
			}
		}
	}
	return imagesOf(ss.Messages[messageID])
}

func imagesOf(ms *store.MessageState) []ImageItem {
	if ms == nil {
		return nil
	}
	var out []ImageItem
	for _, p := range ms.Parts {
		pd, ok := mediaPart(p.Part)
		if !ok || !strings.HasPrefix(pd.Mime, "image/") {
			continue
		}
		out = append(out, ImageItem{Name: pd.Name, Mime: pd.Mime, Ref: pd.Ref, Data: pd.Data})
	}
	return out
}

// mediaData is what the image Dialog and the Media_Gallery read from an
// `attachment` or `file` part (Requirements 22.18, 22.19).
type mediaData struct {
	Name string
	Mime string
	Ref  string // path or Core file path; "" for inline data
	Data []byte // inline bytes, nil when the part has none
}

// mediaPart decodes an `attachment` or `file` part. Part data may carry mime,
// filename or name, path, url or source, and data (a data: address or a base64
// body). It reports false for any other part type or data that is not JSON.
func mediaPart(p wire.Part) (mediaData, bool) {
	if p.Type != "file" && p.Type != "attachment" {
		return mediaData{}, false
	}
	var d struct {
		Mime     string `json:"mime"`
		Filename string `json:"filename"`
		Name     string `json:"name"`
		Path     string `json:"path"`
		URL      string `json:"url"`
		Source   string `json:"source"`
		Data     string `json:"data"`
		UploadID string `json:"upload_id"`
	}
	if json.Unmarshal(p.Data, &d) != nil {
		return mediaData{}, false
	}
	out := mediaData{Name: d.Filename, Mime: d.Mime}
	if out.Name == "" {
		out.Name = d.Name
	}
	ref := d.Path
	if ref == "" {
		ref = d.Source
	}
	if ref == "" {
		ref = d.URL
	}
	if strings.HasPrefix(ref, "data:") {
		out.Data = decodeDataURL(ref)
		ref = ""
	}
	if len(out.Data) == 0 && d.Data != "" {
		if strings.HasPrefix(d.Data, "data:") {
			out.Data = decodeDataURL(d.Data)
		} else if b, err := base64.StdEncoding.DecodeString(d.Data); err == nil {
			out.Data = b
		}
	}
	out.Ref = strings.TrimPrefix(ref, "file://")
	if out.Name == "" {
		out.Name = out.Ref
	}
	if out.Name == "" {
		out.Name = d.UploadID
	}
	return out, true
}
func decodeDataURL(u string) []byte {
	if _, b64, ok := strings.Cut(u, ";base64,"); ok {
		b, _ := base64.StdEncoding.DecodeString(b64)
		return b
	}
	return nil
}

// LoadLocalImage reads an image from a local path.
func LoadLocalImage(path string) ([]byte, error) { return os.ReadFile(path) }

// ImagePreview shows image attachments as half blocks. Left and right switch
// between images. With NoColor set, or when the data is not an image, it shows
// a text line instead.
type ImagePreview struct {
	emitter
	session string
	items   []ImageItem
	cur     int
	// NoColor selects the text fallback (NO_COLOR).
	NoColor bool
	cache   map[int][]string
	cacheW  int
	cacheH  int
}

// NewImagePreview creates the preview and asks the app to load every image
// whose bytes are not inline.
func NewImagePreview(sessionID string, items []ImageItem, noColor bool) *ImagePreview {
	d := &ImagePreview{session: sessionID, items: items, NoColor: noColor, cache: map[int][]string{}}
	for i := range d.items {
		it := &d.items[i]
		if len(it.Data) == 0 && it.Ref != "" {
			it.Loading = true
			d.effect(EffLoadImage, "session_id", sessionID, "index", strconv.Itoa(i), "ref", it.Ref, "name", it.Name)
		} else if len(it.Data) == 0 {
			it.Partial = true
		}
	}
	return d
}

// Items returns the images of the dialog.
func (d *ImagePreview) Items() []ImageItem { return append([]ImageItem(nil), d.items...) }

// Update implements Updater.
func (d *ImagePreview) Update(msg any) Result {
	if v, ok := msg.(ImageLoaded); ok && v.Index >= 0 && v.Index < len(d.items) {
		it := &d.items[v.Index]
		it.Loading, it.Data, it.Partial, it.Err = false, v.Data, v.Partial, v.Err
		if len(v.Data) == 0 {
			it.Partial = true
		}
		delete(d.cache, v.Index)
	}
	return Result{}
}

// Key implements Dialog.
func (d *ImagePreview) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Is("enter"):
		return Result{Done: true}
	case k.Is("right"), k.Is("l"), k.Is("tab"):
		if n := len(d.items); n > 0 {
			d.cur = (d.cur + 1) % n
		}
	case k.Is("left"), k.Is("h"), k.Is("shift+tab"):
		if n := len(d.items); n > 0 {
			d.cur = (d.cur + n - 1) % n
		}
	}
	return Result{}
}

func (d *ImagePreview) body(w, h int) []string {
	if len(d.items) == 0 {
		return []string{"  No images in this message"}
	}
	it := d.items[d.cur]
	switch {
	case it.Loading:
		return []string{"  Loading " + it.Name + "..."}
	case len(it.Data) == 0:
		msg := render.ImageFallback(it.Name, 0, 0) + " preview unavailable (partial)"
		if it.Err != "" {
			msg += ": " + it.Err
		}
		return []string{msg}
	}
	img, err := render.Decode(it.Data)
	if err != nil {
		return []string{render.ImageFallback(it.Name, 0, 0) + " cannot be decoded: " + err.Error()}
	}
	b := img.Bounds()
	if d.NoColor {
		return []string{render.ImageFallback(it.Name, b.Dx(), b.Dy())}
	}
	if d.cacheW != w || d.cacheH != h {
		d.cache, d.cacheW, d.cacheH = map[int][]string{}, w, h
	}
	if c, ok := d.cache[d.cur]; ok {
		return c
	}
	lines := render.HalfBlock(img, w, h)
	d.cache[d.cur] = lines
	return lines
}

// Render implements Dialog.
func (d *ImagePreview) Render(w, h int) []string {
	title := "Image"
	if n := len(d.items); n > 0 {
		it := d.items[d.cur]
		title = "Image " + strconv.Itoa(d.cur+1) + "/" + strconv.Itoa(n) + " " + it.Name
		if it.Partial {
			title += " (partial)"
		}
	}
	room := h - 2
	if room < 1 {
		room = 1
	}
	body := d.body(w, room)
	if len(body) > room {
		body = body[:room]
	}
	out := []string{fit(title, w)}
	out = append(out, body...) // half-block rows carry their own width and reset
	if len(out) < h {
		out = append(out, fit("left/right switch  esc close", w))
	}
	return out
}
