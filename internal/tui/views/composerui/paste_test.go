package composerui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte("body")...)

type upCall struct{ sid, name, mime, data string }

type fakeCoreAPI struct {
	uploads []upCall
	fail    map[string]error
}

func (f *fakeCoreAPI) Commands(context.Context, string) ([]api.CommandInfo, error) { return nil, nil }
func (f *fakeCoreAPI) FindFiles(context.Context, string, string, int) ([]string, error) {
	return nil, nil
}
func (f *fakeCoreAPI) Agents(context.Context) ([]wire.AgentEntry, error) { return nil, nil }
func (f *fakeCoreAPI) Upload(_ context.Context, sid, name, mime string, r io.Reader) (api.Attachment, error) {
	if err := f.fail[name]; err != nil {
		return api.Attachment{}, err
	}
	b, _ := io.ReadAll(r)
	f.uploads = append(f.uploads, upCall{sid, name, mime, string(b)})
	return api.Attachment{ID: "att-" + name, Name: name, Mime: mime}, nil
}

// clipEnv returns a clipboard that holds text, or an image, or nothing.
func clipEnv(text string, image []byte, have ...string) term.ClipReadEnv {
	has := map[string]bool{}
	for _, h := range have {
		has[h] = true
	}
	return term.ClipReadEnv{
		GOOS:     "linux",
		Getenv:   func(string) string { return "" },
		LookPath: func(n string) (string, error) { return "/bin/" + n, boolErr(has[n]) },
		Run: func(_ context.Context, name string, args []string) ([]byte, error) {
			if strings.Contains(strings.Join(args, " "), "image/png") {
				if image == nil {
					return []byte("not a png"), nil
				}
				return image, nil
			}
			if text == "" {
				return nil, errors.New("target not available")
			}
			return []byte(text), nil
		},
	}
}

func boolErr(ok bool) error {
	if ok {
		return nil
	}
	return errors.New("not found")
}

func newCtl(t *testing.T, env term.ClipReadEnv) (*Controller, *fakeCoreAPI) {
	t.Helper()
	f := &fakeCoreAPI{}
	c := NewController(f, nil)
	c.SetClipboard(env, func() time.Time { return time.Unix(1700000000, 0) })
	return c, f
}

func runPaste(c *Controller, owner, sid string) Pasted {
	out := c.paste(context.Background(), store.NewEffect(EffPaste, "owner", owner, "session_id", sid))
	return out[0].(Pasted)
}

func apply(u *UI, in *composer.Input, sid string, msg any) []any {
	return u.Message(msg, in, sid, 1)
}

func TestPasteKeyReadsTextAndInsertsAtCursor(t *testing.T) {
	c, _ := newCtl(t, clipEnv("world", nil, "xclip"))
	u := New(OwnerSession)
	in := composer.NewInput()
	in.Insert("hello ")
	eff, ok := u.Action(in, "s1", "s1", keys.ActComposerPaste)
	if !ok || len(eff.Effects) != 1 || eff.Effects[0].Kind != EffPaste || eff.Effects[0].Args["session_id"] != "s1" {
		t.Fatalf("action %+v ok %v", eff, ok)
	}
	res := runPaste(c, OwnerSession, "s1")
	if res.Text != "world" || res.Err != "" {
		t.Fatalf("%+v", res)
	}
	if msgs := apply(u, in, "s1", res); len(msgs) != 0 || in.Text() != "hello world" {
		t.Fatalf("text %q msgs %v", in.Text(), msgs)
	}
}

func TestPasteKeyUploadsImageAndShowsChipOnlyAfterSuccess(t *testing.T) {
	c, f := newCtl(t, clipEnv("", pngBytes, "xclip"))
	u := New(OwnerSession)
	in := composer.NewInput()
	in.Insert("keep me")
	res := runPaste(c, OwnerSession, "s1")
	if res.Err != "" || res.Att.Ref != "att-clipboard-1700000000.png" || res.Att.Mime != "image/png" {
		t.Fatalf("%+v", res)
	}
	if len(f.uploads) != 1 || f.uploads[0] != (upCall{"s1", "clipboard-1700000000.png", "image/png", string(pngBytes)}) {
		t.Fatalf("uploads %+v", f.uploads)
	}
	if len(in.Chips()) != 0 {
		t.Fatal("chip before the result was applied")
	}
	apply(u, in, "s1", res)
	chips := in.Chips()
	if len(chips) != 1 || chips[0].Kind != composer.ChipAttachment || chips[0].Pending || chips[0].Ref == "" || in.Expand() != "keep me" {
		t.Fatalf("chips %+v text %q", chips, in.Expand())
	}
}

func TestPasteKeyImageUploadFailureToastsAndLeavesComposer(t *testing.T) {
	c, f := newCtl(t, clipEnv("", pngBytes, "xclip"))
	f.fail = map[string]error{"clipboard-1700000000.png": errors.New("413 payload too large")}
	u := New(OwnerSession)
	in := composer.NewInput()
	in.Insert("draft text")
	msgs := apply(u, in, "s1", runPaste(c, OwnerSession, "s1"))
	if len(in.Chips()) != 0 || in.Text() != "draft text" {
		t.Fatalf("chips %v text %q", in.Chips(), in.Text())
	}
	ts, ok := toastOf(msgs)
	if !ok || ts.Level != store.ToastError || !strings.Contains(ts.Text, "413 payload too large") {
		t.Fatalf("toast %+v msgs %v", ts, msgs)
	}
}

func TestPasteKeyWithoutClipboardCommandToasts(t *testing.T) {
	c, _ := newCtl(t, clipEnv("", nil)) // nothing installed
	u := New(OwnerSession)
	in := composer.NewInput()
	in.Insert("x")
	res := runPaste(c, OwnerSession, "s1")
	msgs := apply(u, in, "s1", res)
	ts, ok := toastOf(msgs)
	if !ok || !strings.Contains(ts.Text, "no clipboard command") || in.Text() != "x" || len(in.Chips()) != 0 {
		t.Fatalf("toast %+v ok %v text %q", ts, ok, in.Text())
	}
	c, _ = newCtl(t, clipEnv("", nil, "xclip")) // installed, empty clipboard
	res = runPaste(c, OwnerSession, "s1")
	if ts, ok := toastOf(apply(u, in, "s1", res)); !ok || !strings.Contains(ts.Text, "no text or image") {
		t.Fatalf("empty clipboard toast %+v", ts)
	}
}

func TestPasteKeyOnHomeKeepsAPendingImage(t *testing.T) {
	c, f := newCtl(t, clipEnv("", pngBytes, "xclip"))
	u := New(OwnerHome)
	in := composer.NewInput()
	eff, _ := u.Action(in, "", "", keys.ActComposerPaste)
	if eff.Effects[0].Args["session_id"] != "" {
		t.Fatalf("home must not upload: %+v", eff.Effects[0].Args)
	}
	res := runPaste(c, OwnerHome, "")
	if res.Pending == nil || len(f.uploads) != 0 {
		t.Fatalf("%+v uploads %v", res, f.uploads)
	}
	apply(u, in, "", res)
	p := in.PendingAttachments()
	if len(p) != 1 || p[0].Name != "clipboard-1700000000.png" || in.Display() != "[clipboard-1700000000.png · pending upload]" {
		t.Fatalf("pending %+v display %q", p, in.Display())
	}
	if b, ok := composer.Blob(p[0].ID); !ok || string(b) != string(pngBytes) {
		t.Fatal("image bytes not kept")
	}
	// Another owner's result is ignored.
	other := New(OwnerSession)
	in2 := composer.NewInput()
	apply(other, in2, "", res)
	if len(in2.Chips()) != 0 {
		t.Fatal("a result of another owner was applied")
	}
}

func TestClearActionKeepsUndo(t *testing.T) {
	u := New(OwnerSession)
	in := composer.NewInput()
	in.Insert("some prompt")
	_ = in.InsertChip(composer.Chip{Kind: composer.ChipAttachment, Label: "a.png", Ref: "r"})
	if _, ok := u.Action(in, "s1", "s1", keys.ActComposerClear); !ok {
		t.Fatal("clear not handled")
	}
	if in.Text() != "" || len(in.Chips()) != 0 {
		t.Fatalf("not cleared: %q", in.Text())
	}
	in.Undo()
	if in.Expand() != "some prompt" || len(in.Chips()) != 1 {
		t.Fatalf("undo gave %q %v", in.Expand(), in.Chips())
	}
	if _, ok := u.Action(in, "s1", "s1", keys.ActSubmit); ok {
		t.Fatal("handled an unrelated action")
	}
}

func TestPendingUploadedResolvesChipsAndResubmits(t *testing.T) {
	u := New(OwnerSession)
	in := composer.NewInput()
	_ = in.InsertPending(composer.PendingAttachment{ID: "p1", Name: "a.txt", Mime: "text/plain", Path: "/x/a.txt"})
	_ = in.InsertPending(composer.PendingAttachment{ID: "p2", Name: "b.txt", Mime: "text/plain", Path: "/x/b.txt"})
	// One upload failed: the first is resolved, the failed chip stays pending, a toast shows.
	msgs := apply(u, in, "s9", PendingUploaded{Owner: OwnerSession, SessionID: "s9", Failed: "b.txt", Err: "b.txt: 500",
		Done: map[string]composer.Attachment{"p1": {Name: "a.txt", Ref: "r1", Mime: "text/plain"}}, Resubmit: true})
	if ts, ok := toastOf(msgs); !ok || !strings.Contains(ts.Text, "b.txt") {
		t.Fatalf("toast %v", msgs)
	}
	for _, m := range msgs {
		if _, ok := m.(app.RunAction); ok {
			t.Fatal("resubmitted after a failed upload")
		}
	}
	if p := in.PendingAttachments(); len(p) != 1 || p[0].ID != "p2" {
		t.Fatalf("pending %+v", p)
	}
	msgs = apply(u, in, "s9", PendingUploaded{Owner: OwnerSession, SessionID: "s9", Resubmit: true,
		Done: map[string]composer.Attachment{"p2": {Name: "b.txt", Ref: "r2"}}})
	if len(msgs) != 1 || msgs[0] != (app.RunAction{Action: keys.ActSubmit}) || in.HasPending() {
		t.Fatalf("msgs %v pending %v", msgs, in.HasPending())
	}
}

func TestUploadPendingEffectUploadsInOrder(t *testing.T) {
	c, f := newCtl(t, term.ClipReadEnv{})
	dir := t.TempDir()
	p := filepath.Join(dir, "n.txt")
	if err := os.WriteFile(p, []byte("note"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := []composer.PendingAttachment{{ID: "p1", Name: "n.txt", Mime: "text/plain", Path: p}, {ID: "p2", Name: "gone.txt", Mime: "text/plain", Path: filepath.Join(dir, "gone.txt")}}
	eff := UploadPendingEffect("s5", list, true)
	res := c.uploadPending(context.Background(), eff)[0].(PendingUploaded)
	if res.SessionID != "s5" || res.Failed != "gone.txt" || res.Err == "" || !res.Resubmit || res.Done["p1"].Ref != "att-n.txt" {
		t.Fatalf("%+v", res)
	}
	if len(f.uploads) != 1 || f.uploads[0].sid != "s5" || f.uploads[0].data != "note" {
		t.Fatalf("uploads %+v", f.uploads)
	}
}

func TestPasteOnHomeUsesPendingChipForExistingFiles(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "my shot.png")
	if err := os.WriteFile(img, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	u := New(OwnerHome)
	in := composer.NewInput()
	u.Paste(in, "", "'"+img+"'")
	if p := in.PendingAttachments(); len(p) != 1 || p[0].Name != "my shot.png" || p[0].Path != img {
		t.Fatalf("pending %+v", p)
	}
	in2 := composer.NewInput()
	u.Paste(in2, "", filepath.Join(dir, "missing.png"))
	if in2.HasPending() || !strings.Contains(in2.Text(), "missing.png") {
		t.Fatalf("a missing file must stay text: %q", in2.Text())
	}
}

func TestPrefOptionsFollowTheState(t *testing.T) {
	t.Cleanup(func() { composer.SetOptions(composer.DefaultOptions) })
	env := app.Env{}
	if o := PrefOptions(env); !o.PasteSummary || !o.FileContext {
		t.Fatalf("defaults %+v", o)
	}
	env.State.Prefs.Ext = map[string]any{"paste_summary": false, "file_context": false}
	if o := PrefOptions(env); o.PasteSummary || o.FileContext {
		t.Fatalf("off %+v", o)
	}
}

func toastOf(msgs []any) (store.ToastShown, bool) {
	for _, m := range msgs {
		if t, ok := m.(store.ToastShown); ok {
			return t, true
		}
	}
	return store.ToastShown{}, false
}
