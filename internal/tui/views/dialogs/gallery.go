package dialogs

import (
	"os"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindGallery is the dialog kind of the Media_Gallery (Requirements 22.18 to
// 22.20). Argument: session_id (the active session when omitted).
const KindGallery store.DialogKind = "gallery"

// GalleryEmpty is the text of the Media_Gallery while the session holds no
// `attachment` or `file` part.
const GalleryEmpty = "No media in this session"

// NoPreview is shown for an item that cannot be decoded or is not an image.
const NoPreview = "No preview"

// GalleryItem is one `attachment` or `file` part of the session.
type GalleryItem struct {
	Name string
	Mime string
	// Size is the byte size, -1 when unknown (the item then shows no size).
	Size int64
	// Ref is the path or Core file path; "" for inline data.
	Ref  string
	Data []byte
	// Loading is true while the bytes of an image are fetched.
	Loading bool
	Err     string
}

// GalleryItems returns the `attachment` and `file` parts of the session in
// message order. The size is the length of the inline body, the size of the
// local file when it exists, or -1.
func GalleryItems(st store.State, sessionID string) []GalleryItem {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return nil
	}
	var out []GalleryItem
	for _, ms := range ss.OrderedMessages() {
		if ms == nil {
			continue
		}
		for _, p := range ms.Parts {
			md, ok := mediaPart(p.Part)
			if !ok {
				continue
			}
			it := GalleryItem{Name: md.Name, Mime: md.Mime, Ref: md.Ref, Data: md.Data, Size: -1}
			switch {
			case len(md.Data) > 0:
				it.Size = int64(len(md.Data))
			case md.Ref != "":
				if fi, err := os.Stat(md.Ref); err == nil && fi.Mode().IsRegular() {
					it.Size = fi.Size()
				}
			}
			out = append(out, it)
		}
	}
	return out
}

// GalleryIndexOf returns the position among GalleryItems of the part partID of
// message messageID, -1 when that part is not a media item.
func GalleryIndexOf(st store.State, sessionID, messageID, partID string) int {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return -1
	}
	n := 0
	for _, ms := range ss.OrderedMessages() {
		if ms == nil {
			continue
		}
		for _, p := range ms.Parts {
			if _, ok := mediaPart(p.Part); !ok {
				continue
			}
			if ms.Meta.ID == messageID && p.Part.ID == partID {
				return n
			}
			n++
		}
	}
	return -1
}

// HasMedia reports whether the session has an `attachment` or `file` part. It
// stops at the first one.
func HasMedia(st store.State, sessionID string) bool {
	ss := st.Sessions[sessionID]
	if ss == nil {
		return false
	}
	for _, ms := range ss.OrderedMessages() {
		if ms == nil {
			continue
		}
		for _, p := range ms.Parts {
			if p.Part.Type == "attachment" || p.Part.Type == "file" {
				if _, ok := mediaPart(p.Part); ok {
					return true
				}
			}
		}
	}
	return false
}

// Gallery is the Media_Gallery: one item at a time with its name, MIME type,
// size and, for a decodable image, a Half_Block_Preview. Left and right move
// through the items and wrap at the ends.
type Gallery struct {
	emitter
	session string
	items   []GalleryItem
	cur     int
	// NoColor selects the text fallback (NO_COLOR).
	NoColor bool
	cache   map[int][]string
	cacheW  int
	cacheH  int
	copied  bool
}

// NewGallery creates the gallery and asks the app to load every image whose
// bytes are not inline.
func NewGallery(sessionID string, items []GalleryItem, noColor bool) *Gallery {
	g := &Gallery{session: sessionID, items: items, NoColor: noColor, cache: map[int][]string{}}
	for i := range g.items {
		it := &g.items[i]
		if len(it.Data) == 0 && it.Ref != "" && strings.HasPrefix(it.Mime, "image/") {
			it.Loading = true
			g.effect(EffLoadImage, "session_id", sessionID, "index", strconv.Itoa(i), "ref", it.Ref, "name", it.Name)
		}
	}
	return g
}

// Items returns the items of the gallery.
func (g *Gallery) Items() []GalleryItem { return append([]GalleryItem(nil), g.items...) }

// Index returns the position of the shown item, 0 when there is none.
func (g *Gallery) Index() int { return g.cur }

// Position returns `n/m` for the shown item, "" when there is none.
func (g *Gallery) Position() string {
	if len(g.items) == 0 {
		return ""
	}
	return strconv.Itoa(g.cur+1) + "/" + strconv.Itoa(len(g.items))
}

// Next shows the next item and wraps after the last.
func (g *Gallery) Next() {
	if n := len(g.items); n > 0 {
		g.cur = (g.cur + 1) % n
	}
}

// Prev shows the previous item and wraps before the first.
func (g *Gallery) Prev() {
	if n := len(g.items); n > 0 {
		g.cur = (g.cur + n - 1) % n
	}
}

// Update implements Updater: the bytes of a loaded image arrive as ImageLoaded.
func (g *Gallery) Update(msg any) Result {
	if v, ok := msg.(ImageLoaded); ok && v.Index >= 0 && v.Index < len(g.items) {
		it := &g.items[v.Index]
		it.Loading, it.Data, it.Err = false, v.Data, v.Err
		if len(v.Data) > 0 && it.Size < 0 {
			it.Size = int64(len(v.Data))
		}
		delete(g.cache, v.Index)
	}
	return Result{}
}

// Key implements Dialog.
func (g *Gallery) Key(k Key) Result {
	g.copied = false
	switch {
	case k.Cancel(), k.Is("enter"), k.Text == "q":
		return Result{Done: true}
	case k.Is("right"), k.Text == "l", k.Is("tab"):
		g.Next()
	case k.Is("left"), k.Text == "h", k.Is("shift+tab"):
		g.Prev()
	case k.Text == "c", k.Text == "y":
		if len(g.items) > 0 {
			g.effect(EffCopyText, "text", g.items[g.cur].Name)
			g.copied = true
		}
	}
	return Result{}
}

// FormatSize writes a byte count as B, KB or MB with one decimal.
func FormatSize(n int64) string {
	switch {
	case n < 1024:
		return strconv.FormatInt(n, 10) + " B"
	case n < 1024*1024:
		return strconv.FormatFloat(float64(n)/1024, 'f', 1, 64) + " KB"
	default:
		return strconv.FormatFloat(float64(n)/(1024*1024), 'f', 1, 64) + " MB"
	}
}

func (g *Gallery) meta(it GalleryItem) string {
	mime := it.Mime
	if mime == "" {
		mime = "unknown type"
	}
	s := mime
	if it.Size >= 0 {
		s += "  " + FormatSize(it.Size)
	}
	return s
}

func (g *Gallery) preview(it GalleryItem, w, h int) []string {
	if !strings.HasPrefix(it.Mime, "image/") {
		return []string{NoPreview}
	}
	if it.Loading {
		return []string{"Loading..."}
	}
	if len(it.Data) == 0 {
		return []string{NoPreview}
	}
	img, err := render.Decode(it.Data)
	if err != nil {
		return []string{NoPreview}
	}
	if g.NoColor {
		b := img.Bounds()
		return []string{render.ImageFallback(it.Name, b.Dx(), b.Dy())}
	}
	if g.cacheW != w || g.cacheH != h {
		g.cache, g.cacheW, g.cacheH = map[int][]string{}, w, h
	}
	if c, ok := g.cache[g.cur]; ok {
		return c
	}
	lines := render.HalfBlock(img, w, h)
	g.cache[g.cur] = lines
	return lines
}

// Render implements Dialog.
func (g *Gallery) Render(w, h int) []string {
	if len(g.items) == 0 {
		out := []string{fit("Media", w), fit(GalleryEmpty, w)}
		if len(out) < h {
			out = append(out, fit("esc close", w))
		}
		return out
	}
	it := g.items[g.cur]
	out := []string{fit("Media "+g.Position()+"  "+it.Name, w), fit(g.meta(it), w)}
	room := h - 3
	if room < 1 {
		room = 1
	}
	body := g.preview(it, w, room)
	if len(body) > room {
		body = body[:room]
	}
	out = append(out, body...) // half-block rows carry their own width and reset
	if len(out) < h {
		hint := "left/right switch  c copy name  esc close"
		if g.copied {
			hint = "name copied  " + hint
		}
		out = append(out, fit(hint, w))
	}
	return out
}

func init() {
	Register(KindGallery, func(env Env, d store.DialogState) *Entry {
		id := d.Args["session_id"]
		if id == "" {
			id = env.State.Route.SessionID
		}
		g := NewGallery(id, GalleryItems(env.State, id), false)
		// Argument index: the item to show first (a click on an attachment row).
		if i, err := strconv.Atoi(d.Args["index"]); err == nil && i >= 0 && i < len(g.items) {
			g.cur = i
		}
		return &Entry{Dialog: g}
	})
}
