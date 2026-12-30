package composerui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
)

// Effect kinds added for the paste key and for pending attachments.
const (
	EffPaste         store.EffectKind = "composer_paste"          // owner, session_id
	EffUploadPending store.EffectKind = "composer_upload_pending" // owner, session_id, pending, resubmit
)

// UploadTimeout bounds the upload of one pasted image or pending attachment batch.
const UploadTimeout = 30 * time.Second

// Pasted is the result of EffPaste. Exactly one of Text, Att, Pending and Err
// is set. Att is a clipboard image that the Core accepted; Pending is one that
// waits for a session (Home_View).
type Pasted struct {
	Owner     string
	SessionID string
	Text      string
	Att       composer.Attachment
	Pending   *composer.PendingAttachment
	Err       string
}

// PendingUploaded is the result of EffUploadPending, and of the upload that
// follows the creation of a session from the Home_View. Done holds the
// attachments that were uploaded, by pending ID. When Err is set the upload of
// Failed did not go through; its chip stays pending.
type PendingUploaded struct {
	Owner     string
	SessionID string
	Done      map[string]composer.Attachment
	Failed    string
	Err       string
	// Resubmit asks the view to submit the prompt after a complete upload.
	Resubmit bool
}

// ComposerMessage marks the result as a change of the composer.
func (Pasted) ComposerMessage() {}

// ComposerMessage marks the result as a change of the composer.
func (PendingUploaded) ComposerMessage() {}

// clipState holds what the paste effect needs besides the Core API.
type clipState struct {
	mu  sync.Mutex
	env term.ClipReadEnv
	now func() time.Time
}

// SetClipboard replaces the platform commands that read the clipboard and the
// clock that names the image. Tests use it; the default reads the real
// clipboard.
func (c *Controller) SetClipboard(env term.ClipReadEnv, now func() time.Time) {
	c.clip.mu.Lock()
	c.clip.env, c.clip.now = env, now
	c.clip.mu.Unlock()
}

func (c *Controller) clipboard() (term.ClipReadEnv, time.Time) {
	c.clip.mu.Lock()
	defer c.clip.mu.Unlock()
	env := c.clip.env
	if env.GOOS == "" {
		env.GOOS = runtime.GOOS
	}
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	now := time.Now
	if c.clip.now != nil {
		now = c.clip.now
	}
	return env, now()
}

func (c *Controller) registerPaste(r *app.Runner) {
	r.Custom[EffPaste] = c.paste
	r.Custom[EffUploadPending] = c.uploadPending
}

// ClipboardErrorText turns a clipboard failure into the reason of a toast.
func ClipboardErrorText(err error) string {
	switch {
	case errors.Is(err, term.ErrNoClipboardReader):
		return "no clipboard command is installed (wl-paste, xclip, pngpaste or powershell)"
	case errors.Is(err, term.ErrNoClipboardImage):
		return "the clipboard holds no text or image"
	}
	return err.Error()
}

// paste reads the clipboard: text is returned to insert, an image is uploaded
// (a session exists) or kept as a pending attachment (Home_View). The chip of an
// image appears only after the upload succeeded (Requirement 21.45).
func (c *Controller) paste(ctx context.Context, e store.Effect) []any {
	res := Pasted{Owner: e.Args["owner"], SessionID: e.Args["session_id"]}
	env, now := c.clipboard()
	clip, err := term.ReadClipboard(env)
	if err != nil {
		res.Err = ClipboardErrorText(err)
		return []any{res}
	}
	if clip.Text != "" {
		res.Text = clip.Text
		return []any{res}
	}
	if len(clip.Image) > composer.MaxPendingBytes {
		res.Err = "the clipboard image is larger than 32 MiB"
		return []any{res}
	}
	name := term.ClipImageName(now)
	if res.SessionID == "" {
		id := composer.NewPendingID()
		composer.StashBlob(id, clip.Image)
		res.Pending = &composer.PendingAttachment{ID: id, Name: name, Mime: "image/png"}
		return []any{res}
	}
	ctx, cancel := context.WithTimeout(ctx, UploadTimeout)
	defer cancel()
	up, err := c.api.Upload(ctx, res.SessionID, name, "image/png", bytes.NewReader(clip.Image))
	if err != nil {
		res.Err = "the upload failed: " + err.Error()
		return []any{res}
	}
	res.Att = composer.Attachment{Name: name, Ref: up.ID, Mime: "image/png"}
	if up.Name != "" {
		res.Att.Name = up.Name
	}
	if up.Mime != "" {
		res.Att.Mime = up.Mime
	}
	return []any{res}
}

type sessionUploader struct {
	c   *Controller
	sid string
}

func (u sessionUploader) Upload(ctx context.Context, name, mime string, data []byte) (composer.Attachment, error) {
	a, err := u.c.api.Upload(ctx, u.sid, name, mime, bytes.NewReader(data))
	if err != nil {
		return composer.Attachment{}, err
	}
	out := composer.Attachment{Name: a.Name, Ref: a.ID, Mime: a.Mime}
	if out.Name == "" {
		out.Name = name
	}
	if out.Mime == "" {
		out.Mime = mime
	}
	return out, nil
}

// uploadPending uploads the pending attachments of a session in order.
func (c *Controller) uploadPending(ctx context.Context, e store.Effect) []any {
	a := e.Args
	res := PendingUploaded{Owner: a["owner"], SessionID: a["session_id"], Resubmit: a["resubmit"] != ""}
	var list []composer.PendingAttachment
	if err := json.Unmarshal([]byte(a["pending"]), &list); err != nil {
		res.Err = err.Error()
		return []any{res}
	}
	ctx, cancel := context.WithTimeout(ctx, UploadTimeout*time.Duration(max(len(list), 1)))
	defer cancel()
	out := composer.UploadPending(ctx, sessionUploader{c: c, sid: res.SessionID}, list, nil)
	res.Done = out.Done
	if out.Err != nil {
		res.Err = out.Err.Error()
		res.Failed = out.Failed.Name
	}
	return []any{res}
}

// UploadPendingEffect returns the effect that uploads the pending attachments
// of the session sessionID. With resubmit the view submits the prompt once all
// of them are uploaded.
func UploadPendingEffect(sessionID string, list []composer.PendingAttachment, resubmit bool) store.Effect {
	b, _ := json.Marshal(list)
	kv := []string{"owner", OwnerSession, "session_id", sessionID, "pending", string(b)}
	if resubmit {
		kv = append(kv, "resubmit", "1")
	}
	return store.NewEffect(EffUploadPending, kv...)
}

// Action runs the composer actions that need the clipboard or the UI: clear
// and paste. syncSession is the session the popups search in; uploadSession is
// the session an image uploads to, "" in the Home_View where it stays pending.
// handled is false for any other action. in may be nil.
func (u *UI) Action(in *composer.Input, syncSession, uploadSession string, a keys.Action) (out app.Outcome, handled bool) {
	switch a {
	case keys.ActComposerClear:
		if in == nil || !in.Clear() {
			return out, false // nothing to clear: the root falls back to exit
		}
		out.Effects = u.Sync(in, syncSession)
		return out, true
	case keys.ActComposerPaste:
		if in != nil {
			out.Effects = []store.Effect{store.NewEffect(EffPaste, "owner", u.owner, "session_id", uploadSession)}
		}
		return out, true
	}
	return out, false
}

// pasteFile keeps a pasted path to an image or document as a pending
// attachment when the file exists, and reports whether it did (Home_View).
func pasteFile(in *composer.Input, text string) bool {
	p, ok := AttachPath(text)
	if !ok {
		return false
	}
	path := p
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		path = filepath.Join(home, path[2:])
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	return in.InsertPending(composer.PendingAttachment{Name: filepath.Base(path), Mime: MimeFor(path), Path: path}) == nil
}

// messagePasted applies Pasted and returns the toasts to show.
func (u *UI) messagePasted(m Pasted, in *composer.Input, sessionID string, toast func(string) []any) []any {
	if m.Owner != u.owner || m.SessionID != sessionID {
		return nil
	}
	switch {
	case m.Err != "":
		return toast("Could not paste: " + m.Err)
	case m.Text != "":
		if in.Paste(m.Text) != nil {
			in.Insert(m.Text)
		}
	case m.Pending != nil:
		if err := in.InsertPending(*m.Pending); err != nil {
			return toast("Could not attach the image: " + err.Error())
		}
	case m.Att.Ref != "":
		if err := in.InsertChip(composer.Chip{Kind: composer.ChipAttachment, Label: m.Att.Name, Ref: m.Att.Ref, Mime: m.Att.Mime}); err != nil {
			return toast("Could not attach the image: " + err.Error())
		}
	}
	return nil
}

// messageUploaded applies PendingUploaded: it replaces the marks of the
// uploaded attachments, toasts a failure, and asks for the submit when asked.
func (u *UI) messageUploaded(m PendingUploaded, in *composer.Input, sessionID string, toast func(string) []any) []any {
	if m.Owner != u.owner || m.SessionID != sessionID {
		return nil
	}
	for id, att := range m.Done {
		in.ResolvePending(id, att)
	}
	if m.Err != "" {
		return toast("Could not upload the attachment: " + m.Err)
	}
	if m.Resubmit {
		return []any{app.RunAction{Action: keys.ActSubmit}}
	}
	return nil
}
