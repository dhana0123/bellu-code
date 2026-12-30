package home_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// seqCore records the order of the Core calls of a first prompt.
type seqCore struct {
	*fakeAPI
	smu     sync.Mutex
	seq     []string
	files   []wire.FileRef
	failOn  string
	uploads map[string]string
}

func (c *seqCore) note(s string) {
	c.smu.Lock()
	c.seq = append(c.seq, s)
	c.smu.Unlock()
}

func (c *seqCore) CreateSession(ctx context.Context, in api.CreateSession) (wire.SessionInfo, error) {
	c.note("create")
	return c.fakeAPI.CreateSession(ctx, in)
}

func (c *seqCore) Upload(_ context.Context, sid, name, mime string, r io.Reader) (api.Attachment, error) {
	if name == c.failOn {
		c.note("upload-failed:" + name)
		return api.Attachment{}, errors.New("file too large")
	}
	b, _ := io.ReadAll(r)
	c.smu.Lock()
	if c.uploads == nil {
		c.uploads = map[string]string{}
	}
	c.uploads[name] = sid + ":" + string(b)
	c.smu.Unlock()
	c.note("upload:" + name)
	return api.Attachment{ID: "att-" + name, Name: name, Mime: mime}, nil
}

func (c *seqCore) Prompt(ctx context.Context, sid string, in wire.PromptRequest) error {
	c.note("prompt")
	c.smu.Lock()
	c.files = in.Files
	c.smu.Unlock()
	return c.fakeAPI.Prompt(ctx, sid, in)
}

func pendingRig(t *testing.T, core *seqCore) (*app.Headless, *home.View) {
	t.Helper()
	scope := home.Scope{ProjectID: "p1"}
	ctrl := home.NewController(core, scope, func() time.Time { return t0 })
	runner := &app.Runner{API: core.fakeAPI, Now: func() time.Time { return t0 }}
	ctrl.Register(runner)
	reg := app.NewRegistry()
	v := home.New(ctrl, home.Options{Version: "1", Path: projectPath, Scope: scope})
	home.Register(reg, v)
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, 80, 24), v
}

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHomePasteOfAFilePathKeepsAPendingChip(t *testing.T) {
	core := &seqCore{fakeAPI: &fakeAPI{}}
	h, _ := pendingRig(t, core)
	path := writeFile(t, "diagram.png", "PNG")
	h.Send(tea.PasteMsg{Content: path})
	in := h.Model().Input()
	if p := in.PendingAttachments(); len(p) != 1 || p[0].Name != "diagram.png" || p[0].Mime != "image/png" || p[0].Path != path {
		t.Fatalf("pending %+v text %q", p, in.Display())
	}
	mustContain(t, text(h, 80, 24), "[diagram.png · pending upload]")
	if len(core.seq) != 0 {
		t.Fatalf("Core called before submit: %v", core.seq)
	}
	// A path that is no file stays text.
	h.Send(tea.PasteMsg{Content: "/no/such/file.png"})
	if len(in.PendingAttachments()) != 1 || !strings.Contains(in.Text(), "/no/such/file.png") {
		t.Fatalf("missing file: %q", in.Display())
	}
}

func TestHomeSubmitCreatesSessionUploadsThenSendsPrompt(t *testing.T) {
	core := &seqCore{fakeAPI: &fakeAPI{}}
	h, _ := pendingRig(t, core)
	a := writeFile(t, "a.txt", "alpha")
	id := composer.NewPendingID()
	composer.StashBlob(id, []byte("IMG"))
	in := h.Model().Input()
	_ = in.InsertPending(composer.PendingAttachment{Name: "a.txt", Mime: "text/plain", Path: a})
	_ = in.InsertPending(composer.PendingAttachment{ID: id, Name: "clipboard-1.png", Mime: "image/png"})
	typeText(h, "look")
	h.Send(press("enter"))
	if got := strings.Join(core.seq, ","); got != "create,upload:a.txt,upload:clipboard-1.png,prompt" {
		t.Fatalf("order %s", got)
	}
	if core.uploads["a.txt"] != "new1:alpha" || core.uploads["clipboard-1.png"] != "new1:IMG" {
		t.Fatalf("uploads %v", core.uploads)
	}
	if len(core.files) != 2 || core.files[0].Kind != "upload" || core.files[0].UploadID != "att-a.txt" || core.files[1].UploadID != "att-clipboard-1.png" {
		t.Fatalf("files %+v", core.files)
	}
	if h.State().Route.SessionID != "new1" || len(core.prompts) != 1 || core.prompts[0] != "look" {
		t.Fatalf("route %+v prompts %v", h.State().Route, core.prompts)
	}
}

func TestHomeUploadFailureOpensSessionAndSendsNoPrompt(t *testing.T) {
	core := &seqCore{fakeAPI: &fakeAPI{}, failOn: "b.txt"}
	scope := home.Scope{ProjectID: "p1"}
	ctrl := home.NewController(core, scope, func() time.Time { return t0 })
	runner := &app.Runner{API: core.fakeAPI, Now: func() time.Time { return t0 }}
	ctrl.Register(runner)
	a, b := writeFile(t, "a.txt", "alpha"), writeFile(t, "b.txt", "beta")
	list := `[{"id":"p1","name":"a.txt","mime":"text/plain","path":` + quote(a) + `},{"id":"p2","name":"b.txt","mime":"text/plain","path":` + quote(b) + `}]`
	out := runner.Custom[home.EffStart](context.Background(), store.NewEffect(home.EffStart, "text", "go", "pending", list))
	var created, navigated bool
	var up *composerui.PendingUploaded
	for _, m := range out {
		switch m := m.(type) {
		case store.SessionCreated:
			created = true
		case store.Navigate:
			navigated = m.Route.Kind == store.RouteSession && m.Route.SessionID == "new1"
		case composerui.PendingUploaded:
			up = &m
		}
	}
	if !created || !navigated || up == nil {
		t.Fatalf("messages %#v", out)
	}
	if up.Owner != composerui.OwnerSession || up.SessionID != "new1" || up.Failed != "b.txt" || !strings.Contains(up.Err, "file too large") {
		t.Fatalf("result %+v", up)
	}
	if att := up.Done["p1"]; att.Ref != "att-a.txt" || len(up.Done) != 1 {
		t.Fatalf("done %+v", up.Done)
	}
	if got := strings.Join(core.seq, ","); got != "create,upload:a.txt,upload-failed:b.txt" || len(core.prompts) != 0 {
		t.Fatalf("calls %s prompts %v", got, core.prompts)
	}
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }
