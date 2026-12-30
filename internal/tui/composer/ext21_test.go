package composer

// Unit tests of the Composer parts of Requirement 21 (task 22.32) that the
// implementation tests leave open: the whole pending-attachment flow up to the
// prompt (21.47), the Core answer without a name or type (21.45) and the cursor
// position over a pending chip.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// bareUp is an Uploader that answers with only a reference, as a Core may.
type bareUp struct{ names []string }

func (b *bareUp) Upload(_ context.Context, name, _ string, _ []byte) (Attachment, error) {
	b.names = append(b.names, name)
	return Attachment{Ref: "att-" + name}, nil
}

func TestPendingFlowSendsThePromptWithTheUploadedAttachment(t *testing.T) {
	id := NewPendingID()
	StashBlob(id, []byte("PNG"))
	in := NewInput()
	in.Insert("look at ")
	if err := in.InsertPending(PendingAttachment{ID: id, Name: "clipboard-1700000000.png", Mime: "image/png"}); err != nil {
		t.Fatal(err)
	}
	in.Insert(" please")
	core := &fakeCore{}
	if out := Submit(context.Background(), in, core, nil); out.Err != ErrPendingUpload || len(core.prompts) != 0 {
		t.Fatalf("submit before the upload: %+v, %d prompts", out, len(core.prompts))
	}

	up := &bareUp{}
	res := UploadPending(context.Background(), up, in.PendingAttachments(), nil)
	if res.Err != nil || len(up.names) != 1 || up.names[0] != "clipboard-1700000000.png" {
		t.Fatalf("upload: %+v %v", res, up.names)
	}
	// A Core answer without name and type keeps those of the pending chip.
	att := res.Done[id]
	if att.Name != "clipboard-1700000000.png" || att.Mime != "image/png" || att.Ref != "att-clipboard-1700000000.png" {
		t.Fatalf("attachment %+v", att)
	}
	if !in.ResolvePending(id, att) || in.HasPending() {
		t.Fatal("the pending chip was not replaced")
	}
	if got := in.Display(); got != "look at [clipboard-1700000000.png] please" {
		t.Fatalf("display after the upload %q", got)
	}

	out := Submit(context.Background(), in, core, nil)
	if out.Err != nil || out.Action != ActionPrompt || len(core.prompts) != 1 {
		t.Fatalf("submit after the upload: %+v", out)
	}
	req := core.prompts[0]
	if len(req.Attachments) != 1 || req.Attachments[0] != (Attachment{Name: "clipboard-1700000000.png", Ref: "att-clipboard-1700000000.png", Mime: "image/png"}) {
		t.Fatalf("attachments %+v", req.Attachments)
	}
	if in.Text() != "" {
		t.Fatalf("input kept after the Core accepted: %q", in.Text())
	}
}

func TestResolvePendingIgnoresUnknownIDs(t *testing.T) {
	in := NewInput()
	_ = in.InsertPending(PendingAttachment{ID: "p1", Name: "a.txt", Mime: "text/plain", Path: "/x/a.txt"})
	if in.ResolvePending("other", Attachment{Ref: "r"}) {
		t.Fatal("an unknown id changed a chip")
	}
	if !in.HasPending() {
		t.Fatal("the pending chip was lost")
	}
}

func TestReadPendingExpandsTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "notes.md"), []byte("# notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := ReadPending(PendingAttachment{Name: "notes.md", Path: "~/notes.md"})
	if err != nil || string(b) != "# notes" {
		t.Fatalf("read %q %v", b, err)
	}
}

func TestDisplayCursorCountsThePendingChipWidth(t *testing.T) {
	in := NewInput()
	in.Insert("a ")
	_ = in.InsertPending(PendingAttachment{ID: "p1", Name: "b.png", Mime: "image/png", Path: "/x/b.png"})
	in.Insert("c")
	want := len([]rune("a [b.png · " + PendingMark + "]c"))
	if line, col := in.DisplayCursor(); line != 0 || col != want {
		t.Fatalf("cursor %d,%d want 0,%d", line, col, want)
	}
}
