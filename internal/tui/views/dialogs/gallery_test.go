package dialogs

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func mediaPartOf(typ string, m map[string]string) store.PartState {
	raw, _ := json.Marshal(m)
	return store.PartState{Part: wire.Part{Type: typ, Data: raw}}
}

// mediaState builds a session s1 with one message per entry; each entry lists
// the parts of its message.
func mediaState(msgs ...[]store.PartState) store.State {
	st := store.NewState()
	ss := &store.SessionState{Messages: map[string]*store.MessageState{}, Loading: store.LoadLoaded}
	for i, parts := range msgs {
		id := "m" + string(rune('a'+i))
		ss.Order = append(ss.Order, id)
		ss.Messages[id] = &store.MessageState{Meta: wire.Message{ID: id}, Parts: parts}
	}
	st.Sessions = map[string]*store.SessionState{"s1": ss}
	return st
}

func TestGalleryItemsInMessageOrderWithSizes(t *testing.T) {
	png := base64.StdEncoding.EncodeToString(pngBytes(4, 4))
	st := mediaState(
		[]store.PartState{{Part: wire.Part{Type: "text"}}, mediaPartOf("file", map[string]string{"mime": "text/plain", "filename": "n.txt", "path": "/definitely/missing"})},
		[]store.PartState{mediaPartOf("attachment", map[string]string{"mime": "image/png", "name": "a.png", "data": png})},
	)
	items := GalleryItems(st, "s1")
	if len(items) != 2 || items[0].Name != "n.txt" || items[1].Name != "a.png" {
		t.Fatalf("items %+v", items)
	}
	if items[0].Size != -1 || items[1].Size != int64(len(pngBytes(4, 4))) {
		t.Fatalf("sizes %d %d", items[0].Size, items[1].Size)
	}
	if !HasMedia(st, "s1") || HasMedia(mediaState([]store.PartState{{Part: wire.Part{Type: "text"}}}), "s1") || HasMedia(st, "none") {
		t.Fatal("HasMedia")
	}
}

func TestGalleryRenderShowsNameMimeSizePreviewAndPosition(t *testing.T) {
	png := base64.StdEncoding.EncodeToString(pngBytes(8, 8))
	st := mediaState([]store.PartState{
		mediaPartOf("attachment", map[string]string{"mime": "image/png", "name": "a.png", "data": png}),
		mediaPartOf("file", map[string]string{"mime": "application/pdf", "filename": "doc.pdf"}),
		mediaPartOf("attachment", map[string]string{"mime": "image/png", "name": "bad.png", "data": base64.StdEncoding.EncodeToString([]byte("not an image"))}),
	})
	g := NewGallery("s1", GalleryItems(st, "s1"), false)
	out := strings.Join(g.Render(40, 10), "\n")
	for _, want := range []string{"1/3", "a.png", "image/png", "▀"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	g.Key(k("right"))
	out = strings.Join(g.Render(40, 10), "\n")
	if !strings.Contains(out, "2/3") || !strings.Contains(out, "application/pdf") || !strings.Contains(out, NoPreview) {
		t.Fatalf("pdf item:\n%s", out)
	}
	g.Key(k("right"))
	if out = strings.Join(g.Render(40, 10), "\n"); !strings.Contains(out, NoPreview) || strings.Contains(out, "▀") {
		t.Fatalf("undecodable image:\n%s", out)
	}
	g.Key(k("right"))
	if g.Position() != "1/3" {
		t.Fatalf("no wrap: %s", g.Position())
	}
	g.Key(k("left"))
	if g.Position() != "3/3" {
		t.Fatalf("no wrap back: %s", g.Position())
	}
}

func TestGalleryCopiesTheNameAndLoadsPathImages(t *testing.T) {
	st := mediaState([]store.PartState{mediaPartOf("file", map[string]string{"mime": "image/png", "filename": "p.png", "path": "/tmp/p.png"})})
	g := NewGallery("s1", GalleryItems(st, "s1"), false)
	em := g.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffLoadImage || em.Effects[0].Args["ref"] != "/tmp/p.png" {
		t.Fatalf("effects %+v", em.Effects)
	}
	if !strings.Contains(strings.Join(g.Render(40, 8), "\n"), "Loading") {
		t.Fatal("no loading text")
	}
	g.Update(ImageLoaded{Index: 0, Data: pngBytes(4, 4)})
	if !strings.Contains(strings.Join(g.Render(40, 8), "\n"), "▀") {
		t.Fatal("no preview after the load")
	}
	g.Key(Key{Text: "c"})
	em = g.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyText || em.Effects[0].Args["text"] != "p.png" {
		t.Fatalf("copy effects %+v", em.Effects)
	}
	if r := g.Key(k("esc")); !r.Done {
		t.Fatal("esc keeps the gallery open")
	}
}

func TestGalleryEmptyState(t *testing.T) {
	g := NewGallery("s1", nil, false)
	if out := strings.Join(g.Render(40, 6), "\n"); !strings.Contains(out, GalleryEmpty) {
		t.Fatalf("empty state:\n%s", out)
	}
	g.Key(k("right"))
	g.Key(k("left"))
	if g.Position() != "" {
		t.Fatal("position of an empty gallery")
	}
}

func TestImageDialogReadsAttachmentParts(t *testing.T) {
	png := base64.StdEncoding.EncodeToString(pngBytes(4, 4))
	st := mediaState([]store.PartState{
		mediaPartOf("attachment", map[string]string{"mime": "image/png", "name": "att.png", "data": png}),
		mediaPartOf("attachment", map[string]string{"mime": "text/plain", "name": "t.txt"}),
	})
	items := ImageItems(st, "s1", "")
	if len(items) != 1 || items[0].Name != "att.png" || len(items[0].Data) == 0 {
		t.Fatalf("items %+v", items)
	}
}

func TestGalleryRegisteredAsADialogKind(t *testing.T) {
	f, ok := Lookup(KindGallery)
	if !ok {
		t.Fatal("not registered")
	}
	st := mediaState([]store.PartState{mediaPartOf("file", map[string]string{"mime": "text/plain", "filename": "n.txt"})})
	e := f(Env{State: st}, store.DialogState{Kind: KindGallery, Args: map[string]string{"session_id": "s1"}})
	if e == nil || len(e.Dialog.(*Gallery).Items()) != 1 {
		t.Fatalf("entry %+v", e)
	}
}

// Feature: bellu-code-tui, Property 93: Gallery navigation stays in range
// **Validates: Requirements 22.18, 22.19**
func TestPropertyGalleryNavigationStaysInRange(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		kinds := rapid.SliceOfN(rapid.SampledFrom([]string{"attachment", "file", "text", "reasoning"}), 0, 15).Draw(t, "kinds")
		var parts []store.PartState
		want := 0
		for i, kd := range kinds {
			if kd == "text" || kd == "reasoning" {
				parts = append(parts, store.PartState{Part: wire.Part{Type: kd}})
				continue
			}
			want++
			parts = append(parts, mediaPartOf(kd, map[string]string{"mime": "text/plain", "name": "f" + string(rune('a'+i))}))
		}
		g := NewGallery("s1", GalleryItems(mediaState(parts), "s1"), false)
		n := len(g.Items())
		if n != want {
			t.Fatalf("gallery holds %d items, want %d", n, want)
		}
		for _, step := range rapid.SliceOfN(rapid.SampledFrom([]string{"left", "right"}), 0, 40).Draw(t, "steps") {
			g.Key(k(step))
			if n > 0 && (g.Index() < 0 || g.Index() >= n) || n == 0 && g.Index() != 0 {
				t.Fatalf("index %d of %d", g.Index(), n)
			}
		}
		start := g.Index()
		for i := 0; i < n; i++ {
			g.Key(k("right"))
		}
		if g.Index() != start {
			t.Fatalf("%d next presses moved %d to %d", n, start, g.Index())
		}
	})
}
