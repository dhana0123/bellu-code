package composer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// PendingMark is the text that marks a pending attachment chip. The views draw
// it in the `warning` token.
const PendingMark = "pending upload"

// MaxPendingBytes is the largest file or clipboard image a pending attachment
// uploads.
const MaxPendingBytes = 32 << 20

// ErrPendingUpload is returned by Submit while a pending attachment is not
// uploaded yet.
var ErrPendingUpload = errors.New("an attachment is not uploaded yet")

// PendingAttachment is a file or clipboard image that waits for a session to
// upload to (Requirement 21.47). Path names a file; without a Path the bytes
// are in the blob store under ID.
type PendingAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Path string `json:"path,omitempty"`
}

var (
	pendingSeq atomic.Int64
	blobs      = struct {
		mu sync.Mutex
		m  map[string][]byte
	}{m: map[string][]byte{}}
)

// NewPendingID returns an identifier that no other pending attachment has.
func NewPendingID() string { return "pending-" + strconv.FormatInt(pendingSeq.Add(1), 10) }

// StashBlob keeps the bytes of a pending clipboard image under id.
func StashBlob(id string, data []byte) {
	blobs.mu.Lock()
	blobs.m[id] = data
	blobs.mu.Unlock()
}

// Blob returns the bytes stored under id.
func Blob(id string) ([]byte, bool) {
	blobs.mu.Lock()
	defer blobs.mu.Unlock()
	b, ok := blobs.m[id]
	return b, ok
}

// DropBlob forgets the bytes stored under id.
func DropBlob(id string) {
	blobs.mu.Lock()
	delete(blobs.m, id)
	blobs.mu.Unlock()
}

// Chip returns the chip that stands for p.
func (p PendingAttachment) Chip() Chip {
	return Chip{Kind: ChipAttachment, Label: p.Name, Mime: p.Mime, Pending: true, PendingID: p.ID, Path: p.Path}
}

func pendingOf(c Chip) PendingAttachment {
	return PendingAttachment{ID: c.PendingID, Name: c.Label, Mime: c.Mime, Path: c.Path}
}

// InsertPending inserts a chip marked `pending upload` at the cursor.
func (in *Input) InsertPending(p PendingAttachment) error {
	if p.ID == "" {
		p.ID = NewPendingID()
	}
	return in.InsertChip(p.Chip())
}

// PendingAttachments returns the pending attachments in the current text, in order.
func (in *Input) PendingAttachments() []PendingAttachment {
	var out []PendingAttachment
	for _, c := range in.Chips() {
		if c.Kind == ChipAttachment && c.Pending {
			out = append(out, pendingOf(c))
		}
	}
	return out
}

// HasPending reports whether the text holds a pending attachment.
func (in *Input) HasPending() bool { return len(in.PendingAttachments()) > 0 }

// ResolvePending turns the pending chip id into the normal chip of att. It
// reports whether a chip changed. The chip keeps its place in the text.
func (in *Input) ResolvePending(id string, att Attachment) bool {
	done := false
	for r, c := range in.chips {
		if c.Kind != ChipAttachment || !c.Pending || c.PendingID != id {
			continue
		}
		label := att.Name
		if label == "" {
			label = c.Label
		}
		mime := att.Mime
		if mime == "" {
			mime = c.Mime
		}
		in.chips[r] = Chip{Kind: ChipAttachment, Label: label, Ref: att.Ref, Mime: mime}
		done = true
	}
	if done {
		DropBlob(id)
	}
	return done
}

// ReadPending returns the bytes of p: the file, or the stored clipboard image.
func ReadPending(p PendingAttachment) ([]byte, error) {
	if p.Path == "" {
		if b, ok := Blob(p.ID); ok {
			return b, nil
		}
		return nil, fmt.Errorf("%s: the clipboard image is gone", p.Name)
	}
	path := p.Path
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a folder", p.Name)
	}
	if fi.Size() > MaxPendingBytes {
		return nil, fmt.Errorf("%s is larger than 32 MiB", p.Name)
	}
	return os.ReadFile(path)
}

// PendingResult is what UploadPending did.
type PendingResult struct {
	// Done maps the ID of each uploaded attachment to its Core attachment.
	Done map[string]Attachment
	// Failed is the attachment whose upload failed, nil when all went through.
	Failed *PendingAttachment
	// Err is the reason of the failure.
	Err error
}

// UploadPending uploads the attachments in order through up and stops at the
// first failure; the attachments after it are not tried. read loads the bytes
// of one attachment; nil uses ReadPending.
func UploadPending(ctx context.Context, up Uploader, list []PendingAttachment, read func(PendingAttachment) ([]byte, error)) PendingResult {
	if read == nil {
		read = ReadPending
	}
	res := PendingResult{Done: map[string]Attachment{}}
	for _, p := range list {
		fail := func(err error) PendingResult {
			p := p
			res.Failed, res.Err = &p, fmt.Errorf("%s: %w", p.Name, err)
			return res
		}
		data, err := read(p)
		if err != nil {
			return fail(err)
		}
		att, err := up.Upload(ctx, p.Name, p.Mime, data)
		if err != nil {
			return fail(err)
		}
		if att.Name == "" {
			att.Name = p.Name
		}
		if att.Mime == "" {
			att.Mime = p.Mime
		}
		res.Done[p.ID] = att
	}
	return res
}
