package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/google/jsonschema-go/jsonschema"
)

// projectColors are the colour names a project may have: the nine Palette
// names and "" for automatic. It is the one list, used by the contract enum
// and the handler check.
var projectColors = []string{"", "orange", "yellow", "cyan", "green", "red", "pink", "blue", "purple", "grey"}

// fsDirsMax is the most folders GET /api/fs/dirs lists. It is a variable so
// tests can lower it.
var fsDirsMax = 500

// folderAccessNote documents what the folder routes expose. An authenticated
// client can list folder names and add folders anywhere the server process
// can read; no file names or contents are returned.
const folderAccessNote = "An authenticated client can list folder names and add folders anywhere the server process can read. " +
	"Only folder names, paths and a git flag are returned; no file names or file contents are."

// ProjectInfo is one project of project.list.
type ProjectInfo struct {
	session.Project
	Current bool `json:"current" jsonschema:"True for the project of the folder the server was started in"`
	Git     bool `json:"git" jsonschema:"True when the folder is a git repository"`
	Missing bool `json:"missing,omitempty" jsonschema:"True when the folder no longer exists"`
}

// ProjectCreateRequest adds a folder as a project, or makes a new folder for one.
type ProjectCreateRequest struct {
	Path   string `json:"path" jsonschema:"Absolute folder, or one starting with ~/ for the home folder"`
	Create bool   `json:"create,omitempty" jsonschema:"Make the last folder of the path first; the parent must exist and the path must not"`
	Name   string `json:"name,omitempty" jsonschema:"Display name; the folder name by default"`
}

// ProjectUpdateRequest is the body of PATCH /api/project/{id}; absent fields stay as they are.
type ProjectUpdateRequest struct {
	Name  *string `json:"name,omitempty" jsonschema:"Display name, 1 to 128 characters after trimming"`
	Color *string `json:"color,omitempty" jsonschema:"Colour name, or empty for automatic"`
	Root  *string `json:"root,omitempty" jsonschema:"New folder; only for a project whose folder is missing"`
}

// FsDirsQuery selects the folder of GET /api/fs/dirs.
type FsDirsQuery struct {
	Path   string `json:"path,omitempty" jsonschema:"Folder to list, absolute or starting with ~/; the home folder by default"`
	Hidden bool   `json:"hidden,omitempty" jsonschema:"Also list folders whose name starts with a dot"`
}

// DirEntry is one sub-folder of a listing.
type DirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git" jsonschema:"True when the folder is a git repository"`
}

// FsDirs is the response of GET /api/fs/dirs.
type FsDirs struct {
	Path      string     `json:"path" jsonschema:"The listed folder, absolute"`
	Parent    string     `json:"parent,omitempty" jsonschema:"Its parent; empty at the file system root"`
	Dirs      []DirEntry `json:"dirs" jsonschema:"Sub-folders sorted by name ignoring case"`
	Truncated bool       `json:"truncated" jsonschema:"True when there were more than 500 folders"`
}

func init() {
	declare(
		contract.Op{ID: "project.list", Method: "GET", Path: "/api/project",
			Response: map[int]any{200: DataList[ProjectInfo]{}}},
		contract.Op{ID: "project.create", Method: "POST", Path: "/api/project", Request: ProjectCreateRequest{},
			Response: map[int]any{201: ProjectInfo{}}, Errors: []int{400, 404, 409},
			Description: "Adds a folder as a project, or makes the last folder of the path first with create. " + folderAccessNote},
		contract.Op{ID: "project.update", Method: "PATCH", Path: "/api/project/{id}", Request: ProjectUpdateRequest{},
			Response: map[int]any{200: ProjectInfo{}}, Errors: []int{400, 404, 409},
			Description: "Renames a project, sets its colour, or points a missing project at a new folder with root.",
			Refine: func(req, _ *jsonschema.Schema) {
				if p := req.Properties["color"]; p != nil {
					p.Enum = make([]any, len(projectColors))
					for i, c := range projectColors {
						p.Enum[i] = c
					}
				}
			}},
		contract.Op{ID: "project.delete", Method: "DELETE", Path: "/api/project/{id}",
			Response: map[int]any{204: nil}, Errors: []int{404, 409},
			Description: "Closes a project. Its sessions are kept and return when the same folder is added again."},
		contract.Op{ID: "fs.dirs", Method: "GET", Path: "/api/fs/dirs", Query: FsDirsQuery{},
			Response: map[int]any{200: FsDirs{}}, Errors: []int{400, 404},
			Description: "Lists the sub-folders of one folder for the project picker (folder listing). " + folderAccessNote},
	)
}

// expandPath resolves a leading ~, cleans the path and requires an absolute
// result. field names the request field in a validation error.
func (c *Core) expandPath(field, p string) (string, error) {
	p = strings.TrimSpace(p)
	if strings.ContainsRune(p, 0) {
		return "", invalid(field, "must not contain a NUL character")
	}
	switch {
	case p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`):
		if c.d.Home == "" {
			return "", invalid(field, "there is no home folder")
		}
		p = filepath.Join(c.d.Home, p[1:])
	case p == "":
		return "", invalid(field, "required")
	}
	if !filepath.IsAbs(p) {
		return "", invalid(field, "must be an absolute folder or start with ~/")
	}
	return filepath.Clean(p), nil
}

// validProjectName trims name and checks it: 1 to 128 runes, no control characters.
func validProjectName(field, name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 128 {
		return "", invalid(field, "must be 1 to 128 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", invalid(field, "must not contain control characters")
		}
	}
	return name, nil
}

// resolveFolder resolves symlinks of dir and requires a folder. A missing
// path is not_found; a file or an unreadable path is a validation error.
func resolveFolder(field, dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", notFound("folder " + dir)
		}
		return "", invalid(field, "the folder could not be read")
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", invalid(field, "the folder could not be read")
	}
	if !st.IsDir() {
		return "", invalid(field, "not a folder")
	}
	return real, nil
}

func isGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func (c *Core) projectInfo(p session.Project) ProjectInfo {
	return ProjectInfo{Project: p, Current: p.ID == c.d.ProjectID, Git: isGitDir(p.Root), Missing: dirMissing(p.Root)}
}

func (c *Core) projectList(w http.ResponseWriter, r *http.Request) error {
	projects, err := c.d.Store.ListProjects(r.Context())
	if err != nil {
		return err
	}
	out := make([]ProjectInfo, len(projects))
	for i, p := range projects {
		out[i] = c.projectInfo(p)
	}
	return ok(w, http.StatusOK, list(out))
}

// projectCreate adds an existing folder as a project, or with create makes a
// new folder first (os.Mkdir of the last segment; the parent must exist).
// Adding a folder that already is a project returns it.
//
// Security: an authenticated client can add folders anywhere the server
// process can read. The path is cleaned and its symlinks are resolved before
// it is stored.
func (c *Core) projectCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[ProjectCreateRequest](r)
	if err != nil {
		return err
	}
	dir, err := c.expandPath("body.path", req.Path)
	if err != nil {
		return err
	}
	name := ""
	if req.Name != "" {
		if name, err = validProjectName("body.name", req.Name); err != nil {
			return err
		}
	}
	if req.Create {
		parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
		if err != nil {
			return invalid("body.path", "the parent folder must exist")
		}
		if st, err := os.Stat(parent); err != nil || !st.IsDir() {
			return invalid("body.path", "the parent must be a folder")
		}
		target := filepath.Join(parent, filepath.Base(dir))
		if _, err := os.Lstat(target); err == nil {
			return &codedError{code: CodeConflict, message: "a file or folder already exists at " + dir}
		}
		if err := os.Mkdir(target, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return &codedError{code: CodeConflict, message: "a file or folder already exists at " + dir}
			}
			return invalid("body.path", "the folder could not be made: "+err.Error())
		}
		dir = target
	}
	if dir, err = resolveFolder("body.path", dir); err != nil {
		return err
	}
	p, _, err := c.d.Store.AddProject(r.Context(), dir, name)
	if err != nil {
		return err
	}
	info := c.projectInfo(p)
	c.publishProject(info)
	return ok(w, http.StatusCreated, info)
}

// publishProject announces a new or changed project on the event stream.
func (c *Core) publishProject(info ProjectInfo) {
	if c.d.Bus != nil {
		_, _ = c.d.Bus.PublishJSON(event.TypeProjectUpdated, ProjectUpdatedData{Project: info})
	}
}

// fsDirs lists the sub-folders of one folder for the project picker.
//
// Security: an authenticated client can list folder names anywhere the server
// process can read. Only folder names, paths and the git flag are returned;
// no file names or contents.
func (c *Core) fsDirs(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[FsDirsQuery](r)
	if err != nil {
		return err
	}
	if q.Path == "" {
		q.Path = "~"
	}
	dir, err := c.expandPath("query.path", q.Path)
	if err != nil {
		return err
	}
	if dir, err = resolveFolder("query.path", dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return invalid("query.path", "the folder could not be read")
	}
	out := FsDirs{Path: dir, Dirs: []DirEntry{}}
	if parent := filepath.Dir(dir); parent != dir {
		out.Parent = parent
	}
	for _, e := range entries {
		name := e.Name()
		if (!q.Hidden && strings.HasPrefix(name, ".")) || name == "node_modules" {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err == nil {
				isDir = st.IsDir()
			}
		}
		if !isDir {
			continue
		}
		out.Dirs = append(out.Dirs, DirEntry{Name: name, Path: full, Git: isGitDir(full)})
	}
	sort.Slice(out.Dirs, func(i, j int) bool {
		a, b := strings.ToLower(out.Dirs[i].Name), strings.ToLower(out.Dirs[j].Name)
		if a != b {
			return a < b
		}
		return out.Dirs[i].Name < out.Dirs[j].Name
	})
	if len(out.Dirs) > fsDirsMax {
		out.Dirs, out.Truncated = out.Dirs[:fsDirsMax], true
	}
	return ok(w, http.StatusOK, out)
}

// sessionRoot is the folder a session works in: its directory when set,
// else the root of its project (the server's folder for the current
// project). A project that is gone falls back to the server's folder.
func (c *Core) sessionRoot(s session.Session) string {
	if s.Directory != "" {
		return s.Directory
	}
	if s.ProjectID != "" && s.ProjectID != c.d.ProjectID && c.d.Store != nil {
		if p, err := c.d.Store.GetProject(context.Background(), s.ProjectID); err == nil {
			return p.Root
		}
	}
	return c.d.ProjectDir
}

func validProjectColor(field, color string) error {
	for _, c := range projectColors {
		if c == color {
			return nil
		}
	}
	return invalid(field, "must be empty or one of the palette colours")
}

// projectUpdate edits the name, colour or, for a missing project, the folder.
func (c *Core) projectUpdate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[ProjectUpdateRequest](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	id := r.PathValue("id")
	cur, err := c.d.Store.GetProject(ctx, id)
	if err != nil {
		return err
	}
	var u session.ProjectUpdate
	if req.Name != nil {
		name, err := validProjectName("body.name", *req.Name)
		if err != nil {
			return err
		}
		u.Name = &name
	}
	if req.Color != nil {
		if err := validProjectColor("body.color", *req.Color); err != nil {
			return err
		}
		u.Color = req.Color
	}
	if req.Root != nil {
		if !dirMissing(cur.Root) {
			return &codedError{code: CodeConflict, message: "only a project whose folder is missing can change its folder"}
		}
		dir, err := c.expandPath("body.root", *req.Root)
		if err != nil {
			return err
		}
		if dir, err = resolveFolder("body.root", dir); err != nil {
			return err
		}
		u.Root = &dir
	}
	p, err := c.d.Store.UpdateProject(ctx, id, u)
	if err != nil {
		return err
	}
	info := c.projectInfo(p)
	c.publishProject(info)
	return ok(w, http.StatusOK, info)
}

// projectDelete closes a project. The current project and a project with a
// running session stay open.
func (c *Core) projectDelete(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := c.d.Store.GetProject(ctx, id); err != nil {
		return err
	}
	if id == c.d.ProjectID {
		return &codedError{code: CodeConflict, message: "the project of the server's folder cannot be closed"}
	}
	sessions, err := c.d.Store.ListSessions(ctx, id)
	if err != nil {
		return err
	}
	for _, s := range sessions {
		if c.busy(s.ID) {
			return &codedError{code: CodeConflict, message: "a session of the project is running a turn"}
		}
	}
	if err := c.d.Store.CloseProject(ctx, id); err != nil {
		return err
	}
	if c.d.Bus != nil {
		_, _ = c.d.Bus.PublishJSON(event.TypeProjectDeleted, ProjectDeletedData{ID: id})
	}
	return noContent(w)
}
