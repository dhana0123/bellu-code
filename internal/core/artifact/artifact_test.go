package artifact

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func newManager(t *testing.T) (*Manager, string) {
	t.Helper()
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	st := session.NewStore(db, nil)
	s, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: st, Dir: filepath.Join(t.TempDir(), "artifact")}, s.ID
}

func TestCreateUpdateReadDelete(t *testing.T) {
	ctx := context.Background()
	m, sid := newManager(t)
	a, err := m.Create(ctx, sid, Input{Title: " Chart ", Files: map[string]string{
		"index.html":  `<link rel="stylesheet" href="css/app.css"><script src='app.js'></script><a href="https://x.dev">x</a>`,
		"app.js":      "console.log(1)",
		"css/app.css": `body { background: url("../img/dot.svg") }`,
		"img/dot.svg": "<svg/>",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Title != "Chart" || a.Entry != "index.html" || a.Version != 1 || len(a.Files) != 4 || a.Files[0].Path != "app.js" {
		t.Fatalf("created %+v", a)
	}
	if got, err := m.Read(ctx, a.ID, "app.js"); err != nil || got.Text() != "console.log(1)" || got.Binary {
		t.Fatalf("read = %+v %v", got, err)
	}
	pv, err := m.Preview(ctx, a.ID)
	if err != nil || pv.Entry != "index.html" || pv.Binary {
		t.Fatal(err)
	}
	body := pv.Content
	if strings.Contains(body, `"app.js"`) || strings.Contains(body, "css/app.css") || !strings.Contains(body, "https://x.dev") {
		t.Fatalf("preview not inlined: %s", body)
	}
	css := base64.StdEncoding.EncodeToString([]byte(`body { background: url("data:image/svg+xml;base64,` +
		base64.StdEncoding.EncodeToString([]byte("<svg/>")) + `") }`))
	if !strings.Contains(body, css) {
		t.Fatalf("nested css reference not inlined: %s", body)
	}

	title := "Chart v2"
	b, err := m.Update(ctx, a.ID, Change{Title: &title, Files: map[string]string{"app.js": "console.log(2)"}, Remove: []string{"img/dot.svg"}})
	if err != nil || b.Version != 2 || b.Title != title || len(b.Files) != 3 {
		t.Fatalf("update %+v %v", b, err)
	}
	if got, _ := m.Read(ctx, a.ID, "app.js"); got.Text() != "console.log(2)" {
		t.Fatalf("after update = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, a.ID, "v1")); !os.IsNotExist(err) {
		t.Fatal("old version kept")
	}
	if _, err := m.Read(ctx, a.ID, "img/dot.svg"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed file: %v", err)
	}
	// Removing the entry picks another one.
	c, err := m.Update(ctx, a.ID, Change{Remove: []string{"index.html"}})
	if err != nil || c.Entry != "app.js" {
		t.Fatalf("entry after removing it: %+v %v", c, err)
	}
	if err := m.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, a.ID)); !os.IsNotExist(err) {
		t.Fatal("files kept after delete")
	}
	if _, err := m.Read(ctx, a.ID, "app.js"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read after delete: %v", err)
	}
}

func TestValidation(t *testing.T) {
	ctx := context.Background()
	m, sid := newManager(t)
	for name, in := range map[string]Input{
		"no title":    {Files: map[string]string{"a.txt": "x"}},
		"no files":    {Title: "t"},
		"escape":      {Title: "t", Files: map[string]string{"../a.txt": "x"}},
		"absolute":    {Title: "t", Files: map[string]string{"/etc/a": "x"}},
		"backslash":   {Title: "t", Files: map[string]string{`a\b`: "x"}},
		"dot segment": {Title: "t", Files: map[string]string{"a/./b": "x"}},
		"bad entry":   {Title: "t", Entry: "b.txt", Files: map[string]string{"a.txt": "x"}},
		"binary text": {Title: "t", Files: map[string]string{"a.bin": "\xff\xfe"}},
		"bad base64":  {Title: "t", Binary: map[string]string{"a.png": "not base64!"}},
		"twice":       {Title: "t", Files: map[string]string{"a.png": "x"}, Binary: map[string]string{"a.png": "eA=="}},
		"too big":     {Title: "t", Files: map[string]string{"a.txt": strings.Repeat("x", MaxFileBytes+1)}},
		"file/folder": {Title: "t", Files: map[string]string{"a": "x", "a/b": "y"}},
	} {
		if _, err := m.Create(ctx, sid, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := m.Create(ctx, "ses_missing", Input{Title: "t", Files: map[string]string{"a.txt": "x"}}); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("unknown session: %v", err)
	}
	if entries, _ := os.ReadDir(m.Dir); len(entries) != 0 {
		t.Fatalf("files left by failed creates: %v", entries)
	}
}

func TestPruneRemovesOrphans(t *testing.T) {
	ctx := context.Background()
	m, sid := newManager(t)
	a, err := m.Create(ctx, sid, Input{Title: "t", Files: map[string]string{"a.txt": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(m.Dir, a.ID, "v9.tmp"), 0o700)
	if err := m.Store.DeleteSession(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if err := m.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, a.ID)); !os.IsNotExist(err) {
		t.Fatal("orphan folder kept")
	}
}

func TestBinaryFiles(t *testing.T) {
	ctx := context.Background()
	m, sid := newManager(t)
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff}
	enc := base64.StdEncoding.EncodeToString(png)
	a, err := m.Create(ctx, sid, Input{Title: "Chart", Files: map[string]string{"index.html": `<img src="chart.png">`},
		Binary: map[string]string{"chart.png": enc}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Files[0].Path != "chart.png" || !a.Files[0].Binary || a.Files[0].Size != len(png) || a.Files[1].Binary {
		t.Fatalf("files = %+v", a.Files)
	}
	got, err := m.Read(ctx, a.ID, "chart.png")
	if err != nil || !got.Binary || string(got.Bytes) != string(png) || got.Text() != enc || got.ContentType != "image/png" {
		t.Fatalf("read = %+v %v", got, err)
	}
	pv, _ := m.Preview(ctx, a.ID)
	if !strings.Contains(pv.Content, "data:image/png;base64,"+enc) {
		t.Fatalf("image not inlined: %s", pv.Content)
	}
	// An image entry is returned base64-encoded.
	entry := "chart.png"
	b, err := m.Update(ctx, a.ID, Change{Entry: &entry, Binary: map[string]string{"dot.gif": "R0lGODlh"}})
	if err != nil || b.Entry != "chart.png" || len(b.Files) != 3 {
		t.Fatalf("update = %+v %v", b, err)
	}
	pv, _ = m.Preview(ctx, a.ID)
	if !pv.Binary || pv.Content != enc || pv.ContentType != "image/png" {
		t.Fatalf("image preview = %+v", pv)
	}
	// Binary files survive an update that only touches another file.
	if got, _ := m.Read(ctx, a.ID, "chart.png"); string(got.Bytes) != string(png) {
		t.Fatal("binary file changed by an update")
	}
}
