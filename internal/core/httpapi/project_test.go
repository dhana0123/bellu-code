package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

func TestProjectCreateListAndSessions(t *testing.T) {
	e := newEnv(t)
	list := decode[DataList[ProjectInfo]](t, e.do("GET", "/api/project", ""))
	if len(list.Data) != 1 || !list.Data[0].Current {
		t.Fatalf("start = %+v", list.Data)
	}
	other := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(other, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := e.do("POST", "/api/project", `{"path":`+strconv.Quote(other)+`}`)
	if rec.Code != 201 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	p := decode[ProjectInfo](t, rec)
	if p.Name != "shop" || !p.Git || p.Current {
		t.Fatalf("project = %+v", p)
	}
	if again := decode[ProjectInfo](t, e.do("POST", "/api/project", `{"path":`+strconv.Quote(other+"/")+`}`)); again.ID != p.ID {
		t.Fatalf("re-add made another project: %+v", again)
	}
	// A session of the new project works in its folder; listing all shows both projects' sessions.
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	if s.ProjectID != p.ID || s.Directory != p.Root {
		t.Fatalf("session = %+v", s)
	}
	decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if all := decode[DataList[SessionInfo]](t, e.do("GET", "/api/session?all=true", "")); len(all.Data) != 2 {
		t.Fatalf("all = %d", len(all.Data))
	}
	if own := decode[DataList[SessionInfo]](t, e.do("GET", "/api/session", "")); len(own.Data) != 1 {
		t.Fatalf("default project = %d", len(own.Data))
	}
	// Resetting the folder goes back to the session's own project.
	if back := decode[SessionInfo](t, e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":""}`)); back.Directory != p.Root {
		t.Fatalf("reset = %q", back.Directory)
	}
	if rec := e.do("POST", "/api/session", `{"project_id":"prj_nope"}`); rec.Code != 404 {
		t.Fatalf("unknown project: %d", rec.Code)
	}
}

func TestProjectCreateNewFolderAndErrors(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	dir := filepath.Join(base, "new-app")
	if rec := e.do("POST", "/api/project", `{"path":`+strconv.Quote(filepath.Join(base, "a", "x"))+`,"create":true}`); rec.Code != 400 {
		t.Fatalf("create with missing parent: %d", rec.Code)
	}
	rec := e.do("POST", "/api/project", `{"path":`+strconv.Quote(dir)+`,"create":true,"name":"New app"}`)
	if rec.Code != 201 || decode[ProjectInfo](t, rec).Name != "New app" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatal("folder not made")
	}
	if rec := e.do("POST", "/api/project", `{"path":`+strconv.Quote(dir)+`,"create":true}`); rec.Code != 409 {
		t.Fatalf("create existing: %d", rec.Code)
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	for body, code := range map[string]int{
		`{"path":"relative/dir"}`:                           400,
		`{"path":""}`:                                       400,
		`{"path":` + strconv.Quote(file) + `}`:              400,
		`{"path":` + strconv.Quote(dir+"-missing") + `}`:    404,
		`{"path":"~/` + filepath.Base(e.dir) + `-nothere"}`: 404,
	} {
		if rec := e.do("POST", "/api/project", body); rec.Code != code {
			t.Fatalf("%s: %d, want %d", body, rec.Code, code)
		}
	}
}

func TestFsDirs(t *testing.T) {
	e := newEnv(t)
	root := t.TempDir()
	for _, d := range []string{"b", "A/.git", ".hidden", "node_modules"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644)
	rec := e.do("GET", "/api/fs/dirs?path="+root, "")
	if rec.Code != 200 {
		t.Fatalf("dirs: %d %s", rec.Code, rec.Body)
	}
	out := decode[FsDirs](t, rec)
	if out.Path != root || out.Parent != filepath.Dir(root) || len(out.Dirs) != 2 || out.Dirs[0].Name != "A" || !out.Dirs[0].Git || out.Dirs[1].Name != "b" {
		t.Fatalf("dirs = %+v", out)
	}
	if hidden := decode[FsDirs](t, e.do("GET", "/api/fs/dirs?hidden=true&path="+root, "")); len(hidden.Dirs) != 3 {
		t.Fatalf("hidden = %+v", hidden.Dirs)
	}
	if rec := e.do("GET", "/api/fs/dirs?path="+root+"/nope", ""); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/fs/dirs?path=rel", ""); rec.Code != 400 {
		t.Fatalf("relative: %d", rec.Code)
	}
	if home := decode[FsDirs](t, e.do("GET", "/api/fs/dirs", "")); home.Path != e.core.d.Home {
		t.Fatalf("default = %q", home.Path)
	}
}

func TestProjectCreateHardening(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	_ = os.Mkdir(real, 0o755)
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks")
	}
	want, _ := filepath.EvalSymlinks(real)
	if p := decode[ProjectInfo](t, e.do("POST", "/api/project", `{"path":`+strconv.Quote(link)+`}`)); p.Root != want {
		t.Fatalf("root = %q, want %q", p.Root, want)
	}
	for body, code := range map[string]int{
		`{"path":"/tmp/a\u0000b"}`:                               400,
		`{"path":` + strconv.Quote(real) + `,"name":"a\nb"}`:     400,
		`{"path":` + strconv.Quote(real) + `,"name":"` + `   "}`: 400,
		`{"path":` + strconv.Quote(filepath.Join(real, "x")) + `,"create":true,"name":"` + strings.Repeat("n", 129) + `"}`: 400,
	} {
		if rec := e.do("POST", "/api/project", body); rec.Code != code {
			t.Fatalf("%s: %d, want %d", body, rec.Code, code)
		}
	}
	if rec := e.do("GET", "/api/fs/dirs?path=/tmp/a%00b", ""); rec.Code != 400 {
		t.Fatalf("NUL: %d", rec.Code)
	}
	file := filepath.Join(base, "f.txt")
	_ = os.WriteFile(file, nil, 0o644)
	if rec := e.do("GET", "/api/fs/dirs?path="+file, ""); rec.Code != 400 {
		t.Fatalf("file: %d", rec.Code)
	}
}

func TestFsDirsTruncates(t *testing.T) {
	e := newEnv(t)
	old := fsDirsMax
	fsDirsMax = 2
	t.Cleanup(func() { fsDirsMax = old })
	root := t.TempDir()
	for _, d := range []string{"a", "b", "c"} {
		_ = os.Mkdir(filepath.Join(root, d), 0o755)
	}
	if out := decode[FsDirs](t, e.do("GET", "/api/fs/dirs?path="+root, "")); !out.Truncated || len(out.Dirs) != 2 {
		t.Fatalf("out = %+v", out)
	}
}

// addProject adds a folder as a project through the route.
func (e *env) addProject(dir string) ProjectInfo {
	e.t.Helper()
	rec := e.do("POST", "/api/project", `{"path":`+strconv.Quote(dir)+`}`)
	if rec.Code != 201 {
		e.t.Fatalf("add %s: %d %s", dir, rec.Code, rec.Body)
	}
	return decode[ProjectInfo](e.t, rec)
}

// wantError checks the status and the error code of a response.
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if got := decode[ErrorBody](t, rec).Error.Code; got != code {
		t.Fatalf("code %q, want %q", got, code)
	}
}

func TestProjectUpdateNameColourAndErrors(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t.TempDir())
	path := "/api/project/" + p.ID

	rec := e.do("PATCH", path, `{"name":"  Shop  ","color":"purple"}`)
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if got := decode[ProjectInfo](t, rec); got.Name != "Shop" || got.Color != "purple" || got.Root != p.Root {
		t.Fatalf("updated = %+v", got)
	}
	// An absent field stays; an empty colour means automatic.
	if got := decode[ProjectInfo](t, e.do("PATCH", path, `{"color":""}`)); got.Name != "Shop" || got.Color != "" {
		t.Fatalf("clear colour = %+v", got)
	}
	wantError(t, e.do("PATCH", path, `{"name":"   "}`), 400, CodeValidationFailed)
	wantError(t, e.do("PATCH", path, `{"color":"mauve"}`), 400, CodeValidationFailed)
	wantError(t, e.do("PATCH", "/api/project/prj_nope", `{"name":"x"}`), 404, CodeNotFound)
	// A folder that exists cannot be re-pointed.
	wantError(t, e.do("PATCH", path, `{"root":`+strconv.Quote(t.TempDir())+`}`), 409, CodeConflict)
}

func TestProjectLocateMissingFolder(t *testing.T) {
	e := newEnv(t)
	gone := filepath.Join(t.TempDir(), "gone")
	_ = os.Mkdir(gone, 0o755)
	p := e.addProject(gone)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if list := decode[DataList[ProjectInfo]](t, e.do("GET", "/api/project", "")); !projectByID(list.Data, p.ID).Missing {
		t.Fatalf("not reported missing: %+v", list.Data)
	}
	// session.create for a project whose folder is missing is a conflict.
	wantError(t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`), 409, CodeConflict)

	path := "/api/project/" + p.ID
	// The new folder must exist, and must not belong to another project.
	wantError(t, e.do("PATCH", path, `{"root":`+strconv.Quote(gone+"-x")+`}`), 404, CodeNotFound)
	other := e.addProject(t.TempDir())
	wantError(t, e.do("PATCH", path, `{"root":`+strconv.Quote(other.Root)+`}`), 409, CodeConflict)

	moved := t.TempDir()
	got := decode[ProjectInfo](t, e.do("PATCH", path, `{"root":`+strconv.Quote(moved)+`}`))
	want, _ := filepath.EvalSymlinks(moved)
	if got.Root != want || got.Missing {
		t.Fatalf("located = %+v", got)
	}
	if s2 := decode[SessionInfo](t, e.do("GET", "/api/session/"+s.ID, "")); s2.Directory != want {
		t.Fatalf("session directory = %q, want %q", s2.Directory, want)
	}
}

func projectByID(list []ProjectInfo, id string) ProjectInfo {
	for _, p := range list {
		if p.ID == id {
			return p
		}
	}
	return ProjectInfo{}
}

func TestProjectDelete(t *testing.T) {
	e := newEnv(t)
	wantError(t, e.do("DELETE", "/api/project/prj_1", ""), 409, CodeConflict)
	wantError(t, e.do("DELETE", "/api/project/prj_nope", ""), 404, CodeNotFound)

	p := e.addProject(t.TempDir())
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	if rec := e.do("DELETE", "/api/project/"+p.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if list := decode[DataList[ProjectInfo]](t, e.do("GET", "/api/project", "")); projectByID(list.Data, p.ID).ID != "" {
		t.Fatal("closed project still listed")
	}
	if all := decode[DataList[SessionInfo]](t, e.do("GET", "/api/session?all=true", "")); len(all.Data) != 0 {
		t.Fatalf("closed project sessions listed: %d", len(all.Data))
	}
	wantError(t, e.do("DELETE", "/api/project/"+p.ID, ""), 404, CodeNotFound)
	wantError(t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`), 404, CodeNotFound)

	// Adding the folder again brings back the same project and its sessions.
	if again := e.addProject(p.Root); again.ID != p.ID {
		t.Fatalf("re-added id %q, want %q", again.ID, p.ID)
	}
	all := decode[DataList[SessionInfo]](t, e.do("GET", "/api/session?all=true", ""))
	if len(all.Data) != 1 || all.Data[0].ID != s.ID {
		t.Fatalf("restored sessions = %+v", all.Data)
	}
}

func TestProjectDeleteBusySessionIs409(t *testing.T) {
	e := newEnv(t)
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	e.core.d.Runner.Tools = g
	e.core.d.Runner.Provider = fake.New(
		fake.Turn{Parts: []provider.Part{
			provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
			provider.Finish{Reason: provider.FinishToolCalls},
		}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "done"}}},
	)
	p := e.addProject(t.TempDir())
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	if rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"go","model":{"provider_id":"fake","model_id":"m"}}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	<-g.started
	wantError(t, e.do("DELETE", "/api/project/"+p.ID, ""), 409, CodeConflict)
	close(g.release)
	e.waitIdle(s.ID)
	if rec := e.do("DELETE", "/api/project/"+p.ID, ""); rec.Code != 204 {
		t.Fatalf("delete when idle: %d %s", rec.Code, rec.Body)
	}
}

func TestProjectCreateNameTooLongAndParentMissing(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	long := strings.Repeat("n", 129)
	wantError(t, e.do("POST", "/api/project", `{"path":`+strconv.Quote(filepath.Join(base, "a"))+`,"create":true,"name":"`+long+`"}`), 400, CodeValidationFailed)
	if _, err := os.Stat(filepath.Join(base, "a")); err == nil {
		t.Fatal("folder made despite the invalid name")
	}
	wantError(t, e.do("POST", "/api/project", `{"path":`+strconv.Quote(filepath.Join(base, "no", "a"))+`,"create":true}`), 400, CodeValidationFailed)
	wantError(t, e.do("POST", "/api/project", `{"path":`+strconv.Quote(base)+`,"create":true}`), 409, CodeConflict)
}

func TestSessionDirectoryEmptyResetsToProjectRoot(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t.TempDir())
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
	sub := filepath.Join(p.Root, "sub")
	_ = os.Mkdir(sub, 0o755)
	if _, err := e.core.d.Store.SetSessionDirectory(t.Context(), s.ID, sub); err != nil {
		t.Fatal(err)
	}
	rec := e.do("PATCH", "/api/session/"+s.ID+"/directory", `{"directory":""}`)
	if rec.Code != 200 || decode[SessionInfo](t, rec).Directory != p.Root {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
}

func TestProjectEventsReachSubscriber(t *testing.T) {
	e := newEnv(t)
	sub := e.bus.Subscribe()
	defer sub.Close()
	p := e.addProject(t.TempDir())
	e.do("PATCH", "/api/project/"+p.ID, `{"name":"Renamed"}`)
	e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`)
	e.do("DELETE", "/api/project/"+p.ID, "")

	var updated []string
	var deleted string
	timeout := time.After(5 * time.Second)
	for deleted == "" {
		select {
		case ev := <-sub.C:
			switch ev.Type {
			case event.TypeProjectUpdated:
				var d ProjectUpdatedData
				if err := json.Unmarshal(ev.Data, &d); err != nil {
					t.Fatal(err)
				}
				updated = append(updated, d.Project.Name)
			case event.TypeProjectDeleted:
				var d ProjectDeletedData
				if err := json.Unmarshal(ev.Data, &d); err != nil {
					t.Fatal(err)
				}
				deleted = d.ID
			}
		case <-timeout:
			t.Fatalf("no project.deleted; updated = %v", updated)
		}
	}
	// create, update, session.create (touch) each publish project.updated.
	if len(updated) != 3 || updated[1] != "Renamed" || deleted != p.ID {
		t.Fatalf("updated = %v, deleted = %q", updated, deleted)
	}
}

func TestFsDirsDescriptionMentionsFolderListing(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]struct {
			Description string `json:"description"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(OpenAPIDocument(), &doc); err != nil {
		t.Fatal(err)
	}
	for path, method := range map[string]string{"/api/fs/dirs": "get", "/api/project": "post"} {
		if d := doc.Paths[path][method].Description; !strings.Contains(d, "folder names") {
			t.Fatalf("%s %s description = %q", method, path, d)
		}
	}
}
