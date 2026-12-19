package httpapi

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

func TestWorktreeOfNonCurrentProject(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	e.core.d.WorktreeBase = base
	repo := t.TempDir()
	gitRepo(t, repo)
	p := e.addProject(repo)

	rec := e.do("POST", "/api/worktree", `{"branch":"feature/x","project_id":"`+p.ID+`"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	info := decode[worktree.Worktree](t, rec)
	if info.Branch != "feature/x" || !strings.HasPrefix(info.Directory, filepath.Join(base, p.ID)) {
		t.Fatalf("info = %+v", info)
	}
	if l := decode[DataList[worktree.Worktree]](t, e.do("GET", "/api/worktree?project="+p.ID, "")); len(l.Data) != 1 {
		t.Fatalf("list = %+v", l.Data)
	}

	// A session of that project uses it, and a different project_id is rejected.
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	wantError(t, e.do("POST", "/api/worktree", `{"branch":"b","session_id":"`+s.ID+`","project_id":"prj_1"}`), 400, CodeValidationFailed)
	if rec := e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":"`+info.Directory+`"}`); rec.Code != 200 {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
}

func TestWorktreeOfNonGitProjectIs409(t *testing.T) {
	e := newEnv(t)
	e.core.d.WorktreeBase = t.TempDir()
	p := e.addProject(t.TempDir())
	wantError(t, e.do("POST", "/api/worktree", `{"branch":"x","project_id":"`+p.ID+`"}`), 409, CodeConflict)
	wantError(t, e.do("POST", "/api/worktree", `{"branch":"x","project_id":"prj_nope"}`), 404, CodeNotFound)
}
