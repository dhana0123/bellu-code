package httpapi

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

func gitRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-q", "-m", "init")
}

func TestWorktreeRoutes(t *testing.T) {
	e := newEnv(t)
	gitRepo(t, e.dir)
	wtDir := filepath.Join(t.TempDir(), "worktree", "prj_1")
	e.core.d.Worktrees = &worktree.Manager{Root: e.dir, Dir: wtDir}

	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	rec := e.do("POST", "/api/worktree", `{"branch":"feature/x","session_id":"`+s.ID+`"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	info := decode[worktree.Worktree](t, rec)
	if info.Branch != "feature/x" || !strings.HasPrefix(info.Directory, wtDir) {
		t.Fatalf("info = %+v", info)
	}
	got := decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, ""))
	if got.Directory != info.Directory {
		t.Fatalf("session directory = %q", got.Directory)
	}
	if l := decode[DataList[worktree.Worktree]](t, e.do("GET", "/api/worktree", "")); len(l.Data) != 1 {
		t.Fatalf("list = %+v", l)
	}
	if rec = e.do("POST", "/api/worktree", `{"branch":"main"}`); rec.Code != 409 {
		t.Fatalf("checked-out branch: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("POST", "/api/worktree", `{"branch":"a b"}`); rec.Code != 400 {
		t.Fatalf("bad branch: %d %s", rec.Code, rec.Body)
	}

	// Switching back and forth.
	if rec = e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":""}`); rec.Code != 200 || decode[SessionInfo](t, rec).Directory != "" {
		t.Fatalf("switch back: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":"/not/a/worktree"}`); rec.Code != 404 {
		t.Fatalf("bad dir: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":"`+info.Directory+`"}`); rec.Code != 200 {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}

	// Uncommitted work blocks a plain remove.
	if err := os.WriteFile(filepath.Join(info.Directory, "b.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec = e.do("POST", "/api/worktree/remove", `{"directory":"`+info.Directory+`"}`); rec.Code != 409 {
		t.Fatalf("dirty remove: %d %s", rec.Code, rec.Body)
	}
	if rec = e.do("POST", "/api/worktree/finish", `{"directory":"`+info.Directory+`"}`); rec.Code != 204 {
		t.Fatalf("discard: %d %s", rec.Code, rec.Body)
	}
	// The session works in the project folder again.
	if got = decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, "")); got.Directory != "" {
		t.Fatalf("directory after finish = %q", got.Directory)
	}
	if rec = e.do("POST", "/api/worktree/remove", `{"directory":"`+info.Directory+`"}`); rec.Code != 404 {
		t.Fatalf("gone: %d %s", rec.Code, rec.Body)
	}
}

func TestWorktreeRoutesOff(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/worktree", ""); rec.Code != 404 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
}
