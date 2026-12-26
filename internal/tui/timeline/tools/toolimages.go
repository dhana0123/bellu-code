package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Inline images of tool rows (Requirements 22.28 and 22.29).

// ToolImage is one image that a tool part holds.
type ToolImage struct {
	Name string
	Mime string
	// Data is the decoded body, nil when the body is not valid base64.
	Data []byte
}

// MaxToolImages bounds how many images ToolImages reads from one part.
const MaxToolImages = 64

// MaxPreviews is the most previews drawn in a row under a tool row.
const MaxPreviews = 3

// ToolImages returns the images that a tool part holds in `data.output`,
// `data.metadata` and `data.attachments`: every object with a `mime` of
// `image/*` and a `data:` address or a base64 body, and every string that is a
// `data:image/` address. The input of the call is not read. A part with none, or
// a part that is not a tool part, gives nil.
func ToolImages(p wire.Part) []ToolImage {
	if p.Type != wire.PartTool || !bytes.Contains(p.Data, []byte("image/")) {
		return nil
	}
	var root map[string]any
	if json.Unmarshal(p.Data, &root) != nil {
		return nil
	}
	c := &imgCollect{seen: map[string]bool{}}
	keys := make([]string, 0, len(root))
	for k := range root {
		if k != "input" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		c.visit(root[k], 0)
	}
	return c.out
}

type imgCollect struct {
	out  []ToolImage
	seen map[string]bool
}

func (c *imgCollect) add(name, mime, body string) {
	if len(c.out) >= MaxToolImages || body == "" || c.seen[body] {
		return
	}
	c.seen[body] = true
	if strings.HasPrefix(body, "data:") {
		m, b64, ok := strings.Cut(strings.TrimPrefix(body, "data:"), ",")
		if mt, _, _ := strings.Cut(m, ";"); mime == "" {
			mime = mt
		}
		if !ok || !strings.HasSuffix(m, "base64") {
			c.out = append(c.out, ToolImage{Name: name, Mime: mime})
			return
		}
		body = b64
	}
	c.out = append(c.out, ToolImage{Name: name, Mime: mime, Data: decodeB64(body)})
}

func (c *imgCollect) visit(v any, depth int) {
	if depth > 8 || len(c.out) >= MaxToolImages {
		return
	}
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "data:image/") {
			c.add("", "", x)
		}
	case []any:
		for _, e := range x {
			c.visit(e, depth+1)
		}
	case map[string]any:
		mime := firstNonEmpty(str(x["mime"]), str(x["mimeType"]), str(x["mime_type"]))
		if strings.HasPrefix(mime, "image/") {
			body := firstNonEmpty(str(x["url"]), str(x["data"]), str(x["base64"]), str(x["source"]), str(x["content"]))
			if body != "" {
				c.add(firstNonEmpty(str(x["filename"]), str(x["name"]), str(x["path"])), mime, body)
				return
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			c.visit(x[k], depth+1)
		}
	}
}

func decodeB64(s string) []byte {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) > 0 {
			return b
		}
	}
	return nil
}

// ---- how many images a part holds, cached by part and version ----

var imgCount = struct {
	mu sync.Mutex
	m  map[string]int
}{m: map[string]int{}}

func countToolImages(p wire.Part, version int) int {
	if p.Type != wire.PartTool || !bytes.Contains(p.Data, []byte("image/")) {
		return 0
	}
	key := p.ID + "#" + strconv.Itoa(version) + "#" + strconv.Itoa(len(p.Data))
	imgCount.mu.Lock()
	n, ok := imgCount.m[key]
	imgCount.mu.Unlock()
	if ok {
		return n
	}
	n = len(ToolImages(p))
	imgCount.mu.Lock()
	if len(imgCount.m) >= 512 {
		imgCount.m = map[string]int{}
	}
	imgCount.m[key] = n
	imgCount.mu.Unlock()
	return n
}

// PreviewHeight is the height in rows of a preview: a quarter of the terminal
// height, limited to 4 to 8 rows.
func PreviewHeight(termHeight int) int {
	return min(max(termHeight/4, 4), 8)
}

// previewsOn reports whether previews are on for the rows and their height.
func previewsOn(ctx timeline.RowCtx) (bool, int) {
	if ctx.State == nil {
		return true, PreviewHeight(24)
	}
	return ctx.State.Prefs.Bool(prefs.KeyImagePreview), PreviewHeight(ctx.State.Size.Height)
}

// ---- hit markers ----
//
// A row that reacts to a click carries invisible markers: a set underline color
// followed by its reset, which draws nothing and has no width. The click region
// of package app reads the last frame, finds the markers on the clicked line and
// maps them to the part. A marker holds a kind, a number and a 16-bit hash of
// the part id, in the three bytes of the color.

const (
	markHeader = 1 // start of a codemode row header
	markImage  = 2 // start of one preview box, the number is its image index
	markEnd    = 3 // end of the clickable cells
)

var markRe = regexp.MustCompile("\x1b\\[58;2;(\\d+);(\\d+);(\\d+)m\x1b\\[59m")

// PartHash is the 16-bit hash of a part id that a marker holds.
func PartHash(id string) uint16 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	s := h.Sum32()
	return uint16(s>>16) ^ uint16(s)
}

// Marker returns the invisible marker of a kind, a number below 64 and a part id.
func Marker(kind, n int, partID string) string {
	v := uint32(kind&3)<<22 | uint32(n&63)<<16 | uint32(PartHash(partID))
	return fmt.Sprintf("\x1b[58;2;%d;%d;%dm\x1b[59m", v>>16&0xff, v>>8&0xff, v&0xff)
}

// Mark is a marker found on a line of the frame.
type Mark struct {
	Kind int
	N    int
	Hash uint16
	// Col is the cell where the marker stands.
	Col int
}

// Marks returns the markers of a line in order, with the cell of each.
func Marks(line string) []Mark {
	var out []Mark
	for _, m := range markRe.FindAllStringSubmatchIndex(line, -1) {
		r, _ := strconv.Atoi(line[m[2]:m[3]])
		g, _ := strconv.Atoi(line[m[4]:m[5]])
		b, _ := strconv.Atoi(line[m[6]:m[7]])
		v := uint32(r&0xff)<<16 | uint32(g&0xff)<<8 | uint32(b&0xff)
		out = append(out, Mark{Kind: int(v >> 22 & 3), N: int(v >> 16 & 63), Hash: uint16(v), Col: render.Width(line[:m[0]])})
	}
	return out
}

// ClickedMark returns the marker region that holds cell x of a line: the last
// start marker at or before x whose region (up to the next marker) reaches x.
func ClickedMark(line string, x int) (Mark, bool) {
	ms := Marks(line)
	for i, m := range ms {
		if m.Kind == markEnd {
			continue
		}
		end := 1 << 30
		if i+1 < len(ms) {
			end = ms[i+1].Col
		}
		if x >= m.Col && x < end {
			return m, true
		}
	}
	return Mark{}, false
}

// Mark kinds as seen from outside the package.
const (
	MarkHeader = markHeader
	MarkImage  = markImage
)

// ---- drawing ----

type previewKey struct {
	id      string
	version int
	width   int
	noColor bool
	dark    bool
}

var previewCache = struct {
	mu sync.Mutex
	m  map[previewKey][]string
}{m: map[previewKey][]string{}}

// Previews draws the previews of the images of a part: up to MaxPreviews boxes
// twice as wide as they are tall, `h` rows high, side by side, then `+n more`
// when more images exist. A box whose image does not decode shows `No preview`.
// Every line is at most width cells wide. With no color a box is the text
// `[image name WxH]`. The part id is in the invisible markers of each box.
func Previews(partID string, imgs []ToolImage, width, h int, p theme.Profile) []string {
	if len(imgs) == 0 || width < 1 {
		return nil
	}
	if 2*h > width {
		h = max(width/2, 1)
	}
	bw := 2 * h
	shown := min(len(imgs), MaxPreviews)
	moreText := func(n int) string { return "+" + strconv.Itoa(n) + " more" }
	for ; shown > 1; shown-- {
		need := shown*bw + shown - 1
		if shown < len(imgs) {
			need += 1 + render.Width(moreText(len(imgs)-shown))
		}
		if need <= width {
			break
		}
	}
	boxes := make([][]string, shown)
	for i := 0; i < shown; i++ {
		boxes[i] = previewBox(imgs[i], bw, h, p)
	}
	weak := func(s string) string { return paintToken(p, "text-weak", s) }
	lines := make([]string, h)
	for r := 0; r < h; r++ {
		var sb strings.Builder
		for i, b := range boxes {
			if i > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(Marker(markImage, i, partID))
			sb.WriteString(b[r])
		}
		sb.WriteString(Marker(markEnd, 0, partID))
		if r == h/2 && shown < len(imgs) {
			sb.WriteString(" " + weak(moreText(len(imgs)-shown)))
		}
		lines[r] = render.Truncate(sb.String(), width)
	}
	return lines
}

func previewBox(img ToolImage, w, h int, p theme.Profile) []string {
	blank := strings.Repeat(" ", w)
	box := make([]string, h)
	for i := range box {
		box[i] = blank
	}
	// center writes text in the middle rows of the box, wrapped to its width.
	center := func(text string, paint func(string) string) {
		lines := render.Wrap(text, w)
		if len(lines) > h {
			lines = lines[:h]
		}
		top := (h - len(lines)) / 2
		for i, l := range lines {
			l = render.Truncate(l, w)
			pad := max(w-render.Width(l), 0)
			box[top+i] = strings.Repeat(" ", pad/2) + paint(l) + strings.Repeat(" ", pad-pad/2)
		}
	}
	decoded, err := render.Decode(img.Data)
	if err != nil {
		center("No preview", func(s string) string { return paintToken(p, "text-weak", s) })
		return box
	}
	if p.NoColor {
		b := decoded.Bounds()
		center(render.ImageFallback(img.Name, b.Dx(), b.Dy()), func(s string) string { return s })
		return box
	}
	for i, l := range render.HalfBlock(decoded, w, h) {
		if i >= h {
			break
		}
		if n := w - render.Width(l); n > 0 {
			l += strings.Repeat(" ", n)
		}
		box[i] = l
	}
	return box
}

// paintToken colors s with a theme token, unchanged when the profile has no color.
func paintToken(p theme.Profile, tok theme.Token, s string) string {
	fg := tokenSGR(p, tok)
	if fg == "" || s == "" {
		return s
	}
	return "\x1b[" + fg + "m" + s + "\x1b[0m"
}

func previewLines(row timeline.Row, ctx timeline.RowRenderCtx, ext toolRowExt) []string {
	if len(row.Parts) == 0 {
		return nil
	}
	w := ctx.Width - 2
	key := previewKey{row.ID, row.Version, w, ctx.Profile.NoColor, ctx.Profile.Mode == theme.Dark}
	previewCache.mu.Lock()
	cached, ok := previewCache.m[key]
	previewCache.mu.Unlock()
	if ok {
		return cached
	}
	lines := Previews(row.Parts[0].ID, ToolImages(row.Parts[0]), w, ext.H, ctx.Profile)
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	previewCache.mu.Lock()
	if len(previewCache.m) >= 128 {
		previewCache.m = map[previewKey][]string{}
	}
	previewCache.m[key] = lines
	previewCache.mu.Unlock()
	return lines
}

func init() {
	timeline.RegisterLineDecorator(decorateToolRow)
}

// decorateToolRow adds the previews under a tool row and the click markers to
// the header of a codemode row.
func decorateToolRow(row timeline.Row, ctx timeline.RowRenderCtx, lines []string) []string {
	if row.Kind != timeline.RowTool || len(lines) == 0 {
		return lines
	}
	out := lines
	if Canonical(row.Tool) == "codemode" && len(row.Parts) > 0 {
		out = append([]string(nil), lines...)
		out[0] = Marker(markHeader, 0, row.Parts[0].ID) + out[0] + Marker(markEnd, 0, row.Parts[0].ID)
	}
	if ext, ok := row.Ext.(toolRowExt); ok {
		out = append(append([]string(nil), out...), previewLines(row, ctx, ext)...)
	}
	return out
}
