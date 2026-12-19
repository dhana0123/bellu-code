package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

// freshDir makes a new empty folder under base.
func freshDir(t rapid.TB, base string, n *int) string {
	t.Helper()
	*n++
	dir := filepath.Join(base, "d"+strconv.Itoa(*n))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	return dir
}

// Feature: multi-project-workspaces, Property 2: Session root resolution
//
// **Validates: Requirements 1.1, 1.3, 1.4**
func TestPropertySessionRootResolution(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		p := e.addProject(freshDir(rt, base, &n))

		// session.create in another project starts in that project's root.
		s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"project_id":"`+p.ID+`"}`))
		if s.ProjectID != p.ID || s.Directory != p.Root {
			rt.Fatalf("created session = %+v, root %q", s, p.Root)
		}

		// sessionRoot: the directory when set, else the project's root
		// (the server's folder for the current project).
		dir := rapid.SampledFrom([]string{"", "/work/tree", filepath.Join(p.Root, "sub")}).Draw(rt, "directory")
		proj := rapid.SampledFrom([]string{p.ID, "prj_1"}).Draw(rt, "project")
		want := dir
		if want == "" {
			want = p.Root
			if proj == "prj_1" {
				want = e.core.d.ProjectDir
			}
		}
		if got := e.core.sessionRoot(session.Session{ProjectID: proj, Directory: dir}); got != want {
			rt.Fatalf("sessionRoot(%q, %q) = %q, want %q", proj, dir, got, want)
		}
	})
}

// Feature: multi-project-workspaces, Property 5: Missing flag mirrors the file system
//
// **Validates: Requirements 2.5, 13.6**
func TestPropertyMissingFlagMirrorsFileSystem(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		count := rapid.IntRange(1, 5).Draw(rt, "count")
		projects := make([]ProjectInfo, count)
		for i := range projects {
			projects[i] = e.addProject(freshDir(rt, base, &n))
		}
		removed := map[string]bool{}
		for i, p := range projects {
			if rapid.Bool().Draw(rt, "remove"+strconv.Itoa(i)) {
				if err := os.Remove(p.Root); err != nil {
					rt.Fatalf("remove: %v", err)
				}
				removed[p.ID] = true
			}
		}
		list := decode[DataList[ProjectInfo]](t, e.do("GET", "/api/project", ""))
		for _, p := range projects {
			if got := projectByID(list.Data, p.ID); got.ID == "" || got.Missing != removed[p.ID] {
				rt.Fatalf("project %s missing = %v, removed = %v", p.Root, got.Missing, removed[p.ID])
			}
		}
	})
}

// Feature: multi-project-workspaces, Property 7: Path acceptance
//
// **Validates: Requirements 16.2, 16.3, 16.5, 16.6, 16.10**
func TestPropertyPathAcceptance(t *testing.T) {
	e := newEnv(t)
	prefix := rapid.SampledFrom([]string{"", "/", "~", "~/", "./", "../", "/a/", " /a/", `~\`, "/a\x00/"})
	rapid.Check(t, func(rt *rapid.T) {
		in := prefix.Draw(rt, "prefix") + rapid.StringMatching(`[a-z./ ]{0,12}`).Draw(rt, "rest")
		if rapid.Bool().Draw(rt, "wild") {
			in = rapid.String().Draw(rt, "any")
		}
		got, err := e.core.expandPath("body.path", in)
		trimmed := strings.TrimSpace(in)
		pathLike := trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) || filepath.IsAbs(trimmed)
		if err != nil {
			if _, isValidation := err.(*ValidationError); !isValidation {
				rt.Fatalf("%q: error %T is not a validation error", in, err)
			}
			if strings.ContainsRune(trimmed, 0) || !pathLike || trimmed == "" {
				return
			}
			rt.Fatalf("%q rejected: %v", in, err)
		}
		if !filepath.IsAbs(got) || got != filepath.Clean(got) || strings.ContainsRune(got, 0) {
			rt.Fatalf("%q accepted as %q", in, got)
		}
		if !pathLike {
			rt.Fatalf("%q is neither absolute nor ~ but was accepted", in)
		}
	})
}

// Feature: multi-project-workspaces, Property 8: Folder listing returns only folders, ordered and capped
//
// **Validates: Requirements 16.4, 16.8, 16.9**
func TestPropertyFolderListing(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	old := fsDirsMax
	t.Cleanup(func() { fsDirsMax = old })
	n := 0
	name := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z]{1,5}`),
		rapid.StringMatching(`\.[a-z]{1,4}`),
		rapid.Just("node_modules"),
	)
	rapid.Check(t, func(rt *rapid.T) {
		root := freshDir(rt, base, &n)
		target := filepath.Join(base, "target"+strconv.Itoa(n))
		if err := os.Mkdir(target, 0o755); err != nil {
			rt.Fatalf("mkdir: %v", err)
		}
		names := rapid.SliceOfNDistinct(name, 0, 12, func(s string) string { return s }).Draw(rt, "names")
		hidden := rapid.Bool().Draw(rt, "hidden")
		fsDirsMax = rapid.IntRange(1, 6).Draw(rt, "cap")

		var want []string
		files := map[string]bool{}
		for _, nm := range names {
			full := filepath.Join(root, nm)
			var isDir bool
			switch rapid.IntRange(0, 4).Draw(rt, "kind") {
			case 0:
				isDir = true
				_ = os.Mkdir(full, 0o755)
			case 1:
				_ = os.WriteFile(full, []byte("x"), 0o644)
			case 2:
				isDir = true
				_ = os.Symlink(target, full)
			case 3:
				_ = os.Symlink(filepath.Join(target, "nofile"), full) // dangling
			default:
				f := filepath.Join(base, "file"+strconv.Itoa(n))
				_ = os.WriteFile(f, nil, 0o644)
				_ = os.Symlink(f, full)
			}
			if isDir && nm != "node_modules" && (hidden || !strings.HasPrefix(nm, ".")) {
				want = append(want, nm)
			} else {
				files[nm] = true
			}
		}
		sort.Slice(want, func(i, j int) bool {
			a, b := strings.ToLower(want[i]), strings.ToLower(want[j])
			if a != b {
				return a < b
			}
			return want[i] < want[j]
		})
		truncated := len(want) > fsDirsMax
		if truncated {
			want = want[:fsDirsMax]
		}

		rec := e.do("GET", "/api/fs/dirs?hidden="+strconv.FormatBool(hidden)+"&path="+url.QueryEscape(root), "")
		if rec.Code != 200 {
			rt.Fatalf("status %d %s", rec.Code, rec.Body)
		}
		out := decode[FsDirs](t, rec)
		got := make([]string, len(out.Dirs))
		for i, d := range out.Dirs {
			got[i] = d.Name
			if files[d.Name] {
				rt.Fatalf("non-folder %q listed", d.Name)
			}
		}
		if strings.Join(got, "/") != strings.Join(want, "/") || out.Truncated != truncated {
			rt.Fatalf("dirs = %v truncated=%v, want %v truncated=%v", got, out.Truncated, want, truncated)
		}
	})
}

// Feature: multi-project-workspaces, Property 9: Project update validation
//
// **Validates: Requirements 11.3, 11.4, 11.5**
func TestPropertyProjectUpdateValidation(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t.TempDir())
	path := "/api/project/" + p.ID
	names := rapid.OneOf(
		rapid.String(),
		rapid.StringMatching(`[ \t]{0,3}[a-z ]{0,8}[ \t\n]{0,3}`),
		rapid.StringMatching(`[a-z]{120,135}`),
		rapid.Map(rapid.SliceOf(rapid.SampledFrom([]rune{'a', ' ', '\n', '\x00', '\u0085', 'é', '日'})), func(r []rune) string { return string(r) }),
	)
	colours := rapid.OneOf(rapid.SampledFrom(projectColors), rapid.String(), rapid.StringMatching(`[a-z]{2,6}`))
	current := func() ProjectInfo {
		return projectByID(decode[DataList[ProjectInfo]](t, e.do("GET", "/api/project", "")).Data, p.ID)
	}
	rapid.Check(t, func(rt *rapid.T) {
		before := current()

		name := names.Draw(rt, "name")
		body, _ := json.Marshal(ProjectUpdateRequest{Name: &name})
		rec := e.do("PATCH", path, string(body))
		trimmed := strings.TrimSpace(name)
		okName := utf8.RuneCountInString(trimmed) >= 1 && utf8.RuneCountInString(trimmed) <= 128 && !strings.ContainsFunc(trimmed, unicode.IsControl)
		if okName {
			if rec.Code != 200 || decode[ProjectInfo](t, rec).Name != trimmed {
				rt.Fatalf("name %q: %d %s", name, rec.Code, rec.Body)
			}
		} else {
			assertRejected(rt, rec, "body.name")
			if got := current(); got.Name != before.Name {
				rt.Fatalf("rejected name changed the project: %q", got.Name)
			}
		}

		colour := colours.Draw(rt, "colour")
		before = current()
		body, _ = json.Marshal(ProjectUpdateRequest{Color: &colour})
		rec = e.do("PATCH", path, string(body))
		okColour := false
		for _, c := range projectColors {
			okColour = okColour || c == colour
		}
		if okColour {
			if rec.Code != 200 || decode[ProjectInfo](t, rec).Color != colour {
				rt.Fatalf("colour %q: %d %s", colour, rec.Code, rec.Body)
			}
		} else {
			assertRejected(rt, rec, "color")
			if got := current(); got.Color != before.Color {
				rt.Fatalf("rejected colour changed the project: %q", got.Color)
			}
		}
	})
}

// assertRejected requires a 400 validation_failed whose fields name field.
func assertRejected(rt *rapid.T, rec *httptest.ResponseRecorder, field string) {
	rt.Helper()
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		rt.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	if rec.Code != 400 || body.Error.Code != CodeValidationFailed {
		rt.Fatalf("status %d code %q: %s", rec.Code, body.Error.Code, rec.Body)
	}
	for _, f := range body.Error.Fields {
		if strings.Contains(f.Path, field) {
			return
		}
	}
	rt.Fatalf("fields %+v do not name %q", body.Error.Fields, field)
}
