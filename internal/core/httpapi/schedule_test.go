package httpapi

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/artifact"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/plugin"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

func TestScheduleRoutes(t *testing.T) {
	e := newEnv(t)
	woken := 0
	e.core.d.ScheduleWake = func() { woken++ }
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	rec := e.do("POST", "/api/schedule", `{"session_id":"`+s.ID+`","name":"poll","when":{"every":"1 hour"},"ends":{"times":2},"prompt":"check CI"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	sc := decode[session.Schedule](t, rec)
	if sc.Status != session.ScheduleActive || sc.NextDue == nil || *sc.Remaining != 2 || woken != 1 {
		t.Fatalf("created %+v (woken %d)", sc, woken)
	}
	for body, want := range map[string]int{
		`{"session_id":"` + s.ID + `","when":{"every":"5s"},"prompt":"x"}`:                 400,
		`{"session_id":"` + s.ID + `","when":{"in":"5m","cron":"* * * * *"},"prompt":"x"}`: 400,
		`{"session_id":"ses_missing","when":{"in":"5m"},"prompt":"x"}`:                     404,
	} {
		if rec := e.do("POST", "/api/schedule", body); rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	l := decode[DataList[session.Schedule]](t, e.do("GET", "/api/schedule?session_id="+s.ID, ""))
	if len(l.Data) != 1 || l.Data[0].ID != sc.ID {
		t.Fatalf("list = %+v", l)
	}
	if rec := e.do("GET", "/api/schedule", ""); rec.Code != 400 {
		t.Fatalf("list without session: %d", rec.Code)
	}
	p := decode[session.Schedule](t, e.do("POST", "/api/schedule/"+sc.ID+"/pause", ""))
	if p.Status != session.SchedulePaused {
		t.Fatalf("paused = %+v", p)
	}
	r := decode[session.Schedule](t, e.do("POST", "/api/schedule/"+sc.ID+"/resume", ""))
	if r.Status != session.ScheduleActive || r.NextDue == nil {
		t.Fatalf("resumed = %+v", r)
	}
	if rec := e.do("DELETE", "/api/schedule/"+sc.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/schedule/"+sc.ID, ""); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
}

func TestFireScheduleStartsTurn(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	if err := e.core.FireSchedule(context.Background(), session.Schedule{SessionID: s.ID, Prompt: "nightly check"}); err != nil {
		t.Fatal(err)
	}
	rn, _ := e.core.existingRunner(s.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rn.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	msgs, _ := e.core.d.Store.Messages(context.Background(), s.ID)
	if len(msgs) < 2 || msgs[0].Message.Synthetic || !strings.Contains(string(msgs[0].Parts[0].Data), "nightly check") {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestArtifactRoutes(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	if rec := e.do("GET", "/api/artifact?session_id="+s.ID, ""); rec.Code != 404 {
		t.Fatalf("without a manager: %d", rec.Code)
	}
	e.core.d.Artifacts = &artifact.Manager{Store: e.core.d.Store, Dir: filepath.Join(t.TempDir(), "artifact")}
	a, err := e.core.CreateArtifact(context.Background(), s.ID, toolArtifact("Report", map[string]string{
		"index.html": `<script src="a.js"></script>`, "a.js": "1+1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	l := decode[DataList[session.Artifact]](t, e.do("GET", "/api/artifact?session_id="+s.ID, ""))
	if len(l.Data) != 1 || l.Data[0].ID != a.ID {
		t.Fatalf("list = %+v", l)
	}
	f := decode[ArtifactFile](t, e.do("GET", "/api/artifact/"+a.ID+"/file?path=a.js", ""))
	if f.Content != "1+1" || !strings.Contains(f.ContentType, "javascript") {
		t.Fatalf("file = %+v", f)
	}
	if rec := e.do("GET", "/api/artifact/"+a.ID+"/file?path=../x", ""); rec.Code != 400 {
		t.Fatalf("bad path: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/artifact/"+a.ID+"/file?path=missing.js", ""); rec.Code != 404 {
		t.Fatalf("missing file: %d", rec.Code)
	}
	pv := decode[ArtifactPreview](t, e.do("GET", "/api/artifact/"+a.ID+"/preview", ""))
	if pv.Entry != "index.html" || !strings.Contains(pv.Content, "data:") || pv.Version != 1 {
		t.Fatalf("preview = %+v", pv)
	}
	// The tool host refuses another session's artifact.
	other := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	if _, _, err := e.core.ReadArtifact(context.Background(), other.ID, a.ID, "a.js"); err == nil {
		t.Fatal("read across sessions")
	}
	if rec := e.do("DELETE", "/api/artifact/"+a.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/artifact/"+a.ID, ""); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
}

type fakePlugins []plugin.Status

func (f fakePlugins) Statuses() []plugin.Status { return f }

func TestPluginList(t *testing.T) {
	e := newEnv(t)
	if l := decode[DataList[plugin.Status]](t, e.do("GET", "/api/plugin", "")); len(l.Data) != 0 {
		t.Fatalf("list = %+v", l)
	}
	e.core.d.Plugins = fakePlugins{{Name: "lint", Status: plugin.StateRunning, Tools: []string{"lint_run"}, Hooks: []string{}}}
	if l := decode[DataList[plugin.Status]](t, e.do("GET", "/api/plugin", "")); len(l.Data) != 1 || l.Data[0].Tools[0] != "lint_run" {
		t.Fatalf("list = %+v", l)
	}
}

func TestArtifactBinaryAndCopy(t *testing.T) {
	e := newEnv(t)
	e.core.d.Artifacts = &artifact.Manager{Store: e.core.d.Store, Dir: filepath.Join(t.TempDir(), "artifact")}
	root := t.TempDir()
	e.core.d.ProjectDir = root
	e.core.d.Permissions = permission.New(nil, config.Permissions{
		"*": {Action: config.ActionAllow}, "read": {Patterns: []config.PatternRule{{Pattern: "*", Action: config.ActionAllow}, {Pattern: "*.key", Action: config.ActionDeny}}},
	})
	png := []byte{0x89, 'P', 'N', 'G', 0, 0xff}
	if err := os.MkdirAll(filepath.Join(root, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "out", "chart.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	ctx := context.Background()
	a, err := e.core.CreateArtifact(ctx, s.ID, tool.ArtifactInput{Title: "Chart", Entry: "chart.png",
		Copy: map[string]string{"chart.png": "out/chart.png"}, Files: map[string]string{"notes.md": "# hi"}})
	if err != nil {
		t.Fatal(err)
	}
	f := decode[ArtifactFile](t, e.do("GET", "/api/artifact/"+a.ID+"/file?path=chart.png", ""))
	if f.Encoding != "base64" || f.Content != base64.StdEncoding.EncodeToString(png) || f.ContentType != "image/png" {
		t.Fatalf("file = %+v", f)
	}
	pv := decode[ArtifactPreview](t, e.do("GET", "/api/artifact/"+a.ID+"/preview", ""))
	if pv.Encoding != "base64" || pv.Entry != "chart.png" {
		t.Fatalf("preview = %+v", pv)
	}
	if txt := decode[ArtifactFile](t, e.do("GET", "/api/artifact/"+a.ID+"/file?path=notes.md", "")); txt.Encoding != "" || txt.Content != "# hi" {
		t.Fatalf("text file = %+v", txt)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.key"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../outside.png", "/etc/passwd", "out/missing.png", "out", "secret.key"} {
		if _, err := e.core.CreateArtifact(ctx, s.ID, tool.ArtifactInput{Title: "x", Copy: map[string]string{"a.png": bad}}); err == nil {
			t.Errorf("copy of %q accepted", bad)
		}
	}
}
