//go:build !windows

package httpapi

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/shell"
)

func shellAPIEnv(t *testing.T) (*env, SessionInfo, *shell.Registry) {
	t.Helper()
	e := newEnv(t)
	reg := shell.New(t.TempDir(), nil, nil)
	t.Cleanup(reg.CloseAll)
	e.core.d.Shells = reg
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	return e, s, reg
}

func startShell(t *testing.T, reg *shell.Registry, sessionID, command string) shell.Info {
	t.Helper()
	info, err := reg.Start(t.Context(), shell.Spec{Command: command, Workdir: t.TempDir(),
		SessionID: sessionID, Shell: "/bin/sh", Args: []string{"-c"}})
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func waitShellExit(t *testing.T, reg *shell.Registry, id string) shell.Info {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if i, err := reg.Get(id); err == nil && i.Status != shell.StatusRunning {
			return i
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("shell did not exit")
	return shell.Info{}
}

func TestShellListAndGet(t *testing.T) {
	e, s, reg := shellAPIEnv(t)
	info := startShell(t, reg, s.ID, "echo hi")
	waitShellExit(t, reg, info.ID)

	l := decode[DataList[ShellEventData]](t, e.do("GET", "/api/shell", ""))
	if len(l.Data) != 1 || l.Data[0].ID != info.ID || l.Data[0].SessionID != s.ID {
		t.Fatalf("list = %+v", l)
	}
	if l := decode[DataList[ShellEventData]](t, e.do("GET", "/api/shell?session="+s.ID, "")); len(l.Data) != 1 {
		t.Fatalf("filtered list = %+v", l)
	}
	if l := decode[DataList[ShellEventData]](t, e.do("GET", "/api/shell?session=ses_none", "")); len(l.Data) != 0 {
		t.Fatalf("other session list = %+v", l)
	}
	// Single objects are bare, without a data envelope.
	rec := e.do("GET", "/api/shell/"+info.ID, "")
	if rec.Code != 200 {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	g := decode[ShellEventData](t, rec)
	if g.ID != info.ID || g.Command != "echo hi" || g.Status != "exited" {
		t.Fatalf("get = %+v", g)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, wrapped := raw["data"]; wrapped {
		t.Fatalf("get is wrapped: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "output_file") {
		t.Fatalf("get leaks output_file: %s", rec.Body)
	}
	if body := e.do("GET", "/api/shell", "").Body.String(); strings.Contains(body, "output_file") {
		t.Fatalf("list leaks output_file: %s", body)
	}
}

func TestShellOutputPagingAndValidation(t *testing.T) {
	e, s, reg := shellAPIEnv(t)
	info := startShell(t, reg, s.ID, "printf abcdefghij")
	waitShellExit(t, reg, info.ID)
	base := "/api/shell/" + info.ID + "/output"

	p1 := decode[ShellOutput](t, e.do("GET", base+"?cursor=0&limit=4", ""))
	if p1.Output != "abcd" || p1.Cursor != 4 || p1.Size != 10 {
		t.Fatalf("page 1 = %+v", p1)
	}
	p2 := decode[ShellOutput](t, e.do("GET", base+"?cursor=4&limit=100", ""))
	if p2.Output != "efghij" || p2.Cursor != 10 || p2.Size != 10 {
		t.Fatalf("page 2 = %+v", p2)
	}
	if p := decode[ShellOutput](t, e.do("GET", base+"?cursor=10", "")); p.Output != "" || p.Cursor != 10 {
		t.Fatalf("end page = %+v", p)
	}
	for _, q := range []string{"cursor=-1", "cursor=abc", "cursor=1.5", "limit=0", "limit=-3", "limit=x"} {
		if rec := e.do("GET", base+"?"+q, ""); rec.Code != 400 {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	// A limit above the cap is clamped, not rejected.
	if rec := e.do("GET", base+"?limit=99999999999", ""); rec.Code != 200 {
		t.Fatalf("huge limit: %d %s", rec.Code, rec.Body)
	}
}

func TestShellOutputLimitClamp(t *testing.T) {
	e, s, reg := shellAPIEnv(t)
	n := shell.ReadLimit + 1000
	info := startShell(t, reg, s.ID, "head -c "+itoa(n)+" /dev/zero | tr '\\0' a")
	waitShellExit(t, reg, info.ID)
	p := decode[ShellOutput](t, e.do("GET", "/api/shell/"+info.ID+"/output?cursor=0&limit="+itoa(n), ""))
	if len(p.Output) != shell.ReadLimit || p.Cursor != int64(shell.ReadLimit) || p.Size != int64(n) {
		t.Fatalf("len=%d cursor=%d size=%d", len(p.Output), p.Cursor, p.Size)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestShellKillStopsProcess(t *testing.T) {
	e, s, reg := shellAPIEnv(t)
	info := startShell(t, reg, s.ID, "sleep 60")
	if rec := e.do("POST", "/api/shell/"+info.ID+"/kill", ""); rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("kill: %d %q", rec.Code, rec.Body)
	}
	got := waitShellExit(t, reg, info.ID)
	if got.Status != shell.StatusKilled {
		t.Fatalf("status = %s", got.Status)
	}
	if err := processGone(got.PID); err != nil {
		t.Fatal(err)
	}
}

func processGone(pid int) error {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat("/proc/" + itoa(pid)); err != nil {
			return nil
		}
		if _, err := os.Stat("/proc/self"); err != nil { // no procfs (macOS): rely on status
			return nil
		}
		b, err := os.ReadFile("/proc/" + itoa(pid) + "/stat")
		if err != nil || strings.Contains(string(b), ") Z") {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return os.ErrExist
}

// "Inaccessible" means Store.GetSession does not find the shell's session
// (for example it was deleted or belongs to another store); Bellu has no
// per-user ACL. The second shell here belongs to such a session.
func TestShellOfInaccessibleSessionIsHidden(t *testing.T) {
	e, s, reg := shellAPIEnv(t)
	own := startShell(t, reg, s.ID, "sleep 60")
	other := startShell(t, reg, "ses_not_in_store", "sleep 60")

	l := decode[DataList[ShellEventData]](t, e.do("GET", "/api/shell", ""))
	if len(l.Data) != 1 || l.Data[0].ID != own.ID {
		t.Fatalf("list = %+v", l)
	}
	if l := decode[DataList[ShellEventData]](t, e.do("GET", "/api/shell?session=ses_not_in_store", "")); len(l.Data) != 0 {
		t.Fatalf("filtered list = %+v", l)
	}

	unknown := e.do("GET", "/api/shell/shl_unknown", "")
	if unknown.Code != 404 {
		t.Fatalf("unknown: %d", unknown.Code)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/shell/" + other.ID},
		{"GET", "/api/shell/" + other.ID + "/output"},
		{"POST", "/api/shell/" + other.ID + "/kill"},
	} {
		rec := e.do(c.method, c.path, "")
		if rec.Code != 404 || rec.Body.String() != unknown.Body.String() {
			t.Errorf("%s %s: %d %s want 404 %s", c.method, c.path, rec.Code, rec.Body, unknown.Body)
		}
	}
	// The other shell must still be running: kill was refused.
	if i, err := reg.Get(other.ID); err != nil || i.Status != shell.StatusRunning {
		t.Fatalf("other shell = %+v %v", i, err)
	}
	// Unknown ids give the same 404 for output and kill too.
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/shell/shl_unknown/output"},
		{"POST", "/api/shell/shl_unknown/kill"},
	} {
		if rec := e.do(c.method, c.path, ""); rec.Code != 404 || rec.Body.String() != unknown.Body.String() {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestShellRoutesInOpenAPI(t *testing.T) {
	b, err := os.ReadFile("../../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for path, method := range map[string]string{
		"/api/shell":             "get",
		"/api/shell/{id}":        "get",
		"/api/shell/{id}/output": "get",
		"/api/shell/{id}/kill":   "post",
	} {
		if _, ok := doc.Paths[path][method]; !ok {
			t.Errorf("openapi lacks %s %s", method, path)
		}
	}
	if strings.Contains(string(b), `"output_file"`) {
		t.Error("openapi exposes output_file")
	}
}
