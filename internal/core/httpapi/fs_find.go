package httpapi

import (
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

const (
	// fsFindMaxResults is the most paths GET /api/session/{id}/find returns.
	fsFindMaxResults = 50
	// fsFindWalkBudget is the most folder entries one find walks.
	fsFindWalkBudget = 20000
)

// FsFindQuery is the query of GET /api/session/{id}/find.
type FsFindQuery struct {
	Query string `json:"query,omitempty" jsonschema:"Characters the path must contain in order, ignoring case"`
	Limit int    `json:"limit,omitempty" jsonschema:"Most paths to return; at most 50"`
}

// FsFindResult is the response of GET /api/session/{id}/find.
type FsFindResult struct {
	Paths []string `json:"paths" jsonschema:"File paths relative to the session folder, best match first"`
}

func init() {
	declare(contract.Op{ID: "fs.find", Method: "GET", Path: "/api/session/{id}/find", Query: FsFindQuery{},
		Response: map[int]any{200: FsFindResult{}}, Errors: []int{400, 404}})
}

// fsFind lists files of the session folder whose path contains the query
// characters in order. Ignored and hidden folders are skipped.
func (c *Core) fsFind(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[FsFindQuery](r)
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
	root := paths.Root()
	var files []string
	_, err = tool.WalkFiles(r.Context(), root, fsFindWalkBudget, func(rel string) bool {
		if isSubsequence(strings.ToLower(q.Query), strings.ToLower(rel)) {
			files = append(files, rel)
		}
		return false
	})
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, FsFindResult{Paths: rankFsFind(files, q.Query, q.Limit)})
}

// isSubsequence reports whether the runes of needle occur in order in s.
func isSubsequence(needle, s string) bool {
	n := []rune(needle)
	i := 0
	for _, r := range s {
		if i < len(n) && r == n[i] {
			i++
		}
	}
	return i == len(n)
}

// rankFsFind orders matches with a basename match first, then shorter paths,
// then alphabetically, and cuts the list to limit (default and maximum 50).
func rankFsFind(matches []string, query string, limit int) []string {
	if limit <= 0 || limit > fsFindMaxResults {
		limit = fsFindMaxResults
	}
	lq := strings.ToLower(query)
	type scored struct {
		p    string
		base bool
	}
	s := make([]scored, len(matches))
	for i, m := range matches {
		s[i] = scored{m, isSubsequence(lq, strings.ToLower(path.Base(m)))}
	}
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].base != s[j].base {
			return s[i].base
		}
		if len(s[i].p) != len(s[j].p) {
			return len(s[i].p) < len(s[j].p)
		}
		return s[i].p < s[j].p
	})
	out := make([]string, 0, min(limit, len(s)))
	for _, x := range s[:min(limit, len(s))] {
		out = append(out, x.p)
	}
	return out
}
