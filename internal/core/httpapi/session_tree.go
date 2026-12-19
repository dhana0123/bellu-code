package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// sessionTreeMaxEntries is the most entries one GET /api/session/{id}/tree returns.
const sessionTreeMaxEntries = 2000

// treeSkip are folder names never listed: version-control internals.
var treeSkip = map[string]bool{".git": true, ".hg": true, ".svn": true}

// SessionTreeQuery selects the folder of GET /api/session/{id}/tree.
type SessionTreeQuery struct {
	Path string `json:"path,omitempty" jsonschema:"Folder relative to the session folder; empty for the session folder itself"`
}

// TreeEntry is one file or folder of a listing.
type TreeEntry struct {
	Name string `json:"name"`
	Path string `json:"path" jsonschema:"Path relative to the session folder, with forward slashes"`
	Dir  bool   `json:"dir" jsonschema:"True for a folder"`
}

// SessionTree is the response of GET /api/session/{id}/tree.
type SessionTree struct {
	Path      string      `json:"path" jsonschema:"The listed folder relative to the session folder; empty for the session folder"`
	Entries   []TreeEntry `json:"entries" jsonschema:"Folders first, then files, each sorted by name ignoring case"`
	Truncated bool        `json:"truncated" jsonschema:"True when the folder holds more than 2000 entries and only the first are listed"`
}

func init() {
	declare(contract.Op{ID: "session.tree", Method: "GET", Path: "/api/session/{id}/tree", Query: SessionTreeQuery{},
		Response: map[int]any{200: SessionTree{}}, Errors: []int{400, 403, 404}})
}

// sessionTree lists one folder of the session's folder for the file browser.
// Folders outside the session folder, including through symbolic links or
// "..", answer 403.
func (c *Core) sessionTree(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[SessionTreeQuery](r)
	if err != nil {
		return err
	}
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	paths, err := c.resolveSessionRoot(sess)
	if err != nil {
		return err
	}
	target := q.Path
	if target == "" {
		target = "."
	}
	abs, outside, err := paths.Resolve(filepath.FromSlash(target))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &codedError{code: CodeNotFound, message: "folder not found"}
		}
		return &codedError{code: CodeForbidden, message: "path is not accessible"}
	}
	if outside || !withinRoot(paths.Root(), abs) {
		return &codedError{code: CodeForbidden, message: "path is outside the session folder"}
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return &codedError{code: CodeNotFound, message: "folder not found"}
	}
	dirents, err := os.ReadDir(abs)
	if err != nil {
		return &codedError{code: CodeForbidden, message: "folder is not readable"}
	}
	rel := relToRoot(paths.Root(), abs)
	out := SessionTree{Path: rel, Entries: []TreeEntry{}}
	for _, d := range dirents {
		name := d.Name()
		dir := d.IsDir()
		if d.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(abs, name)); err == nil {
				dir = st.IsDir()
			}
		}
		if dir && treeSkip[name] {
			continue
		}
		p := name
		if rel != "" {
			p = rel + "/" + name
		}
		out.Entries = append(out.Entries, TreeEntry{Name: name, Path: p, Dir: dir})
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
	if len(out.Entries) > sessionTreeMaxEntries {
		out.Entries, out.Truncated = out.Entries[:sessionTreeMaxEntries], true
	}
	return ok(w, http.StatusOK, out)
}

// relToRoot is abs relative to root with forward slashes; "" for root itself.
func relToRoot(root, abs string) string {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// withinRoot reports whether abs is root or below it, comparing symlink-free forms.
func withinRoot(root, abs string) bool {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	rel, err := filepath.Rel(root, abs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
