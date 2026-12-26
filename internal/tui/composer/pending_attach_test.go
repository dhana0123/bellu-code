package composer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recUp struct {
	failOn string
	names  []string
	data   map[string]string
}

func (r *recUp) Upload(_ context.Context, name, mime string, data []byte) (Attachment, error) {
	if name == r.failOn {
		return Attachment{}, errors.New("413 too large")
	}
	r.names = append(r.names, name)
	if r.data == nil {
		r.data = map[string]string{}
	}
	r.data[name] = string(data)
	return Attachment{Name: name, Ref: "up-" + name, Mime: mime}, nil
}

func TestPendingChipIsMarkedAndNotSubmitted(t *testing.T) {
	in := NewInput()
	in.Insert("see ")
	if err := in.InsertPending(PendingAttachment{Name: "shot.png", Mime: "image/png", Path: "/tmp/shot.png"}); err != nil {
		t.Fatal(err)
	}
	if got := in.Display(); got != "see [shot.png · pending upload]" {
		t.Fatalf("display %q", got)
	}
	if !in.HasPending() || len(in.PendingAttachments()) != 1 {
		t.Fatal("pending attachment not listed")
	}
	core := &fakeCore{}
	out := Submit(context.Background(), in, core, nil)
	if !errors.Is(out.Err, ErrPendingUpload) || len(core.prompts) != 0 || in.Text() == "" {
		t.Fatalf("submit with a pending chip: %+v, prompts %d", out, len(core.prompts))
	}
}

func TestUploadPendingReplacesMarksInOrderAndStopsAtFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := NewInput()
	_ = in.InsertPending(PendingAttachment{ID: "p1", Name: "a.txt", Mime: "text/plain", Path: path})
	id := NewPendingID()
	StashBlob(id, []byte("PNGDATA"))
	_ = in.InsertPending(PendingAttachment{ID: id, Name: "clipboard-1.png", Mime: "image/png"})
	_ = in.InsertPending(PendingAttachment{ID: "p3", Name: "never.txt", Mime: "text/plain", Path: path})

	up := &recUp{failOn: "never.txt"}
	res := UploadPending(context.Background(), up, in.PendingAttachments(), nil)
	if res.Err == nil || res.Failed == nil || res.Failed.Name != "never.txt" || !strings.Contains(res.Err.Error(), "413") {
		t.Fatalf("result %+v", res)
	}
	if strings.Join(up.names, ",") != "a.txt,clipboard-1.png" || up.data["a.txt"] != "hello" || up.data["clipboard-1.png"] != "PNGDATA" {
		t.Fatalf("uploads %v %v", up.names, up.data)
	}
	for pid, att := range res.Done {
		if !in.ResolvePending(pid, att) {
			t.Fatalf("no chip for %s", pid)
		}
	}
	left := in.PendingAttachments()
	if len(left) != 1 || left[0].ID != "p3" {
		t.Fatalf("still pending: %+v", left)
	}
	var refs []string
	for _, c := range in.Chips() {
		if !c.Pending {
			refs = append(refs, c.Ref)
		}
	}
	if strings.Join(refs, ",") != "up-a.txt,up-clipboard-1.png" {
		t.Fatalf("refs %v", refs)
	}
	if _, ok := Blob(id); ok {
		t.Fatal("blob of an uploaded image was kept")
	}
}

func TestReadPendingRejectsMissingAndLarge(t *testing.T) {
	if _, err := ReadPending(PendingAttachment{ID: "none", Name: "x.png"}); err == nil {
		t.Fatal("missing blob accepted")
	}
	if _, err := ReadPending(PendingAttachment{Name: "x", Path: filepath.Join(t.TempDir(), "nope")}); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := ReadPending(PendingAttachment{Name: "d", Path: t.TempDir()}); err == nil {
		t.Fatal("folder accepted")
	}
}

func TestPasteSummaryOffInsertsVerbatim(t *testing.T) {
	t.Cleanup(func() { SetOptions(DefaultOptions) })
	long := strings.Repeat("row\n", 9) + "end"
	in := NewInput()
	_ = in.Paste(long)
	if len(in.Chips()) != 1 || in.Chips()[0].Kind != ChipPaste {
		t.Fatalf("default should collapse: %v", in.Chips())
	}
	SetOptions(Options{PasteSummary: false, FileContext: true})
	in = NewInput()
	_ = in.Paste(long)
	if len(in.Chips()) != 0 || in.Text() != long {
		t.Fatalf("verbatim paste failed: %q %v", in.Text(), in.Chips())
	}
}

func TestFileContextOffInsertsPlainPath(t *testing.T) {
	t.Cleanup(func() { SetOptions(DefaultOptions) })
	accept := func() *Input {
		in := NewInput()
		in.Insert("look at @ma")
		p := NewPopup(MentionPopup)
		if !p.Update(in.Buffer.Text(), in.Cursor()) {
			t.Fatal("popup did not open")
		}
		p.SetItems([]Item{{Name: "cmd/main.go", Kind: "file"}})
		if !p.Accept(in) {
			t.Fatal("accept failed")
		}
		return in
	}
	in := accept()
	if len(in.Chips()) != 1 {
		t.Fatalf("default should add a chip: %q", in.Text())
	}
	SetOptions(Options{PasteSummary: true, FileContext: false})
	in = accept()
	if len(in.Chips()) != 0 || in.Expand() != "look at @cmd/main.go " {
		t.Fatalf("plain path expected, got %q chips %v", in.Expand(), in.Chips())
	}
}
