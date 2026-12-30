package dialogs

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func textMsg(id, role, text string, at int64) *store.MessageState {
	raw, _ := json.Marshal(map[string]string{"text": text})
	return &store.MessageState{Meta: wire.Message{ID: id, Role: role},
		Parts: []store.PartState{{Part: wire.Part{ID: id + "p", Type: "text", Data: raw, TimeCreated: at}}}}
}

func extSession() store.State {
	st := store.NewState()
	ss := &store.SessionState{Messages: map[string]*store.MessageState{}}
	for i, m := range []struct{ id, role, text string }{{"m1", "user", "fix the bug"}, {"m2", "assistant", "done\nmore"}, {"m3", "user", "thanks"}} {
		ss.Order = append(ss.Order, m.id)
		ss.Messages[m.id] = textMsg(m.id, m.role, m.text, int64(1000*(i+1)))
	}
	st.Sessions = map[string]*store.SessionState{"s1": ss}
	return st
}

func TestJumpFilterAndResult(t *testing.T) {
	st := extSession()
	rows := JumpRows(st, "s1")
	if len(rows) != 3 || rows[1].Snippet != "done" || rows[0].Role != "user" {
		t.Fatalf("rows=%+v", rows)
	}
	d := NewJumpDialog("s1", rows, time.UnixMilli(5000))
	typeStr(d, "thanks")
	if ids := d.IDs(); len(ids) != 1 || ids[0] != "m3" {
		t.Fatalf("ids=%v", ids)
	}
	r := d.Key(k("enter"))
	j, ok := r.Value.(Jump)
	if !r.Done || !r.Accepted || !ok || j.MessageID != "m3" || j.SessionID != "s1" {
		t.Fatalf("r=%+v", r)
	}
	d = NewJumpDialog("s1", rows, time.UnixMilli(5000))
	if r := d.Key(k("enter")); r.Value.(Jump).MessageID != "m3" { // cursor starts on the newest
		t.Fatalf("r=%+v", r)
	}
	if r := d.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatal("esc must cancel")
	}
	if !strings.Contains(strings.Join(d.Render(50, 8), "\n"), "user: fix the bug") {
		t.Fatal("row text missing")
	}
}

func TestSubagentTree(t *testing.T) {
	st := store.NewState()
	st.SessionList = []store.SessionSummary{
		{ID: "root", Title: "Main"},
		{ID: "c2", Title: "Second", ParentID: "root"},
		{ID: "c1", Title: "First", ParentID: "root"},
		{ID: "g1", Title: "Grand", ParentID: "c1"},
		{ID: "other", Title: "Other"},
	}
	st.Sessions = map[string]*store.SessionState{
		"c1": {Meta: wire.SessionInfo{TimeCreated: 1}}, "c2": {Meta: wire.SessionInfo{TimeCreated: 2}},
	}
	d := NewSubagentDialog(st, "g1", time.Now())
	got := strings.Join(d.IDs(), ",")
	if got != "root,c1,g1,c2" {
		t.Fatalf("ids=%s", got)
	}
	typeStr(d, "gra")
	r := d.Key(k("enter"))
	if p, ok := r.Value.(SessionPick); !ok || p.ID != "g1" {
		t.Fatalf("r=%+v", r)
	}
}

func TestStashRestoreAndDelete(t *testing.T) {
	fs := statefiles.NewMemory()
	fs.StashPush(statefiles.StashEntry{Text: "first draft"})
	fs.StashPush(statefiles.StashEntry{Text: "second\nline"})
	d := NewStashDialog(fs)
	if d.Count() != 2 {
		t.Fatalf("count=%d", d.Count())
	}
	d.Key(k("ctrl+d")) // deletes the newest
	if l := fs.StashList(); len(l) != 1 || l[0].Text != "first draft" || d.Count() != 1 {
		t.Fatalf("list=%+v", l)
	}
	r := d.Key(k("enter"))
	s, ok := r.Value.(StashRestore)
	if !ok || !r.Done || s.Entry.Text != "first draft" || len(fs.StashList()) != 0 {
		t.Fatalf("r=%+v", r)
	}
	d = NewStashDialog(fs)
	if !strings.Contains(strings.Join(d.Render(40, 6), "\n"), "Stash is empty") {
		t.Fatal("empty message missing")
	}
	if r := d.Key(k("enter")); r.Done {
		t.Fatal("enter on empty list must not close")
	}
}

func TestErrorDetailsCopyAndScroll(t *testing.T) {
	st := extSession()
	st.Sessions["s1"].Errors = []store.SessionErrorRow{{ProviderID: "p", ModelID: "m", Text: strings.Repeat("boom ", 40)}}
	text := ErrorText(st, "s1")
	if !strings.HasPrefix(text, "p/m\n\n") {
		t.Fatalf("text=%q", text)
	}
	if ErrorText(extSession(), "s1") != "" {
		t.Fatal("no error expected")
	}
	d := NewErrorDetails(text)
	if n := len(d.Render(30, 6)); n != 6 {
		t.Fatalf("rows=%d", n)
	}
	d.Key(k("end"))
	d.Render(30, 6)
	d.Key(k("ctrl+y"))
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffCopyText || em.Effects[0].Args["text"] != text {
		t.Fatalf("em=%+v", em)
	}
	if r := d.Key(k("esc")); !r.Done {
		t.Fatal("esc closes")
	}
}

func pngBytes(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 20), uint8(y * 20), 90, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestImagePreviewItemsAndRender(t *testing.T) {
	st := extSession()
	raw, _ := json.Marshal(map[string]string{"mime": "image/png", "filename": "a.png", "path": "/tmp/a.png"})
	other, _ := json.Marshal(map[string]string{"mime": "text/plain", "filename": "n.txt"})
	ms := st.Sessions["s1"].Messages["m1"]
	ms.Parts = append(ms.Parts, store.PartState{Part: wire.Part{Type: "file", Data: raw}}, store.PartState{Part: wire.Part{Type: "file", Data: other}})
	items := ImageItems(st, "s1", "")
	if len(items) != 1 || items[0].Name != "a.png" || items[0].Ref != "/tmp/a.png" {
		t.Fatalf("items=%+v", items)
	}
	d := NewImagePreview("s1", items, false)
	em := d.Drain()
	if len(em.Effects) != 1 || em.Effects[0].Kind != EffLoadImage {
		t.Fatalf("em=%+v", em)
	}
	if !strings.Contains(strings.Join(d.Render(30, 8), "\n"), "Loading") {
		t.Fatal("loading text missing")
	}
	d.Update(ImageLoaded{Index: 0, Data: pngBytes(8, 8)})
	out := d.Render(30, 8)
	if !strings.Contains(strings.Join(out, "\n"), "▀") {
		t.Fatalf("no half blocks:\n%v", out)
	}
	d.NoColor = true
	d.cache = map[int][]string{}
	if s := strings.Join(d.Render(30, 8), "\n"); strings.Contains(s, "▀") || !strings.Contains(s, "[image a.png 8x8]") {
		t.Fatalf("fallback wrong:\n%s", s)
	}
	d.Update(ImageLoaded{Index: 0, Partial: true, Err: "missing"})
	if s := strings.Join(d.Render(40, 8), "\n"); !strings.Contains(s, "(partial)") {
		t.Fatalf("partial not marked:\n%s", s)
	}
}

func TestImageInlineDataAndPartial(t *testing.T) {
	st := extSession()
	raw, _ := json.Marshal(map[string]string{"mime": "image/png", "name": "x", "url": "data:image/png;base64,AAAA"})
	st.Sessions["s1"].Messages["m3"].Parts = append(st.Sessions["s1"].Messages["m3"].Parts, store.PartState{Part: wire.Part{Type: "file", Data: raw}})
	items := ImageItems(st, "s1", "m3")
	if len(items) != 1 || len(items[0].Data) != 3 || items[0].Ref != "" {
		t.Fatalf("items=%+v", items)
	}
	d := NewImagePreview("s1", []ImageItem{{Name: "gone"}}, false)
	if !d.Items()[0].Partial {
		t.Fatal("item without data or path must be partial")
	}
}

func TestModelDialogProviderShortcut(t *testing.T) {
	d := NewModelDialog(store.NewState())
	d.Drain()
	d.Key(k("ctrl+o"))
	em := d.Drain()
	if len(em.Msgs) != 1 {
		t.Fatalf("em=%+v", em)
	}
	if o, ok := em.Msgs[0].(store.DialogOpened); !ok || o.Dialog.Kind != KindProvider {
		t.Fatalf("msg=%+v", em.Msgs[0])
	}
}

func TestMCPListLoads(t *testing.T) {
	d := NewMCPList()
	if len(d.Drain().Effects) != 1 {
		t.Fatal("load effect expected")
	}
	d.Update(MCPLoaded{Servers: []MCPServer{{Name: "fs", Status: "connected", Tools: 3}}})
	if s := strings.Join(d.Render(50, 6), "\n"); !strings.Contains(s, "fs") || !strings.Contains(s, "3 tools") {
		t.Fatal(s)
	}
}
