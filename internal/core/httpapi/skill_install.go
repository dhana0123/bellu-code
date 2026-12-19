package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/skill"
)

// SkillIndexQuery is the query of GET /api/skill/index.
type SkillIndexQuery struct {
	URL string `json:"url" jsonschema:"HTTPS URL of the skill index"`
}

// SkillIndexEntry is one skill of a skill index.
type SkillIndexEntry struct {
	Name        string `json:"name" jsonschema:"Skill name"`
	Description string `json:"description" jsonschema:"What the skill does"`
	Version     string `json:"version" jsonschema:"Skill version"`
	Installed   bool   `json:"installed" jsonschema:"True when this name and version is in the skill cache"`
}

// SkillInstallRequest is the body of POST /api/skill/install.
type SkillInstallRequest struct {
	URL  string `json:"url" jsonschema:"HTTPS URL of the skill index"`
	Name string `json:"name" jsonschema:"Name of the index entry to install"`
}

func init() {
	declare(
		contract.Op{ID: "skill.index", Method: "GET", Path: "/api/skill/index", Query: SkillIndexQuery{},
			Response: map[int]any{200: DataList[SkillIndexEntry]{}}, Errors: []int{400, 502}},
		contract.Op{ID: "skill.install", Method: "POST", Path: "/api/skill/install", Request: SkillInstallRequest{},
			Response: map[int]any{200: skill.Info{}}, Errors: []int{400, 404, 502}},
	)
}

func (c *Core) httpClient() *http.Client {
	if c.d.HTTPClient != nil {
		return c.d.HTTPClient
	}
	return http.DefaultClient
}

// skillRemoteErr maps a skill fetch or install error to an API error.
func skillRemoteErr(err error) error {
	switch {
	case errors.Is(err, skill.ErrInvalid):
		return &ValidationError{Message: err.Error(), Fields: []FieldError{{Path: "url", Reason: "invalid"}}}
	case errors.Is(err, context.Canceled):
		return err
	case err != nil:
		return &codedError{code: CodeBadGateway, message: err.Error()}
	}
	return nil
}

func (c *Core) skillIndex(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[SkillIndexQuery](r)
	if err != nil {
		return err
	}
	entries, err := skill.FetchIndex(r.Context(), c.httpClient(), q.URL)
	if err != nil {
		return skillRemoteErr(err)
	}
	cache := skill.CacheDir(c.d.Home)
	out := make([]SkillIndexEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, SkillIndexEntry{Name: e.Name, Description: e.Description, Version: e.Version,
			Installed: skillInstalled(cache, e)})
	}
	return ok(w, http.StatusOK, DataList[SkillIndexEntry]{Data: out})
}

func skillInstalled(cache string, e skill.IndexEntry) bool {
	if e.Name == "" || e.Version == "" || e.Name != filepath.Base(e.Name) || e.Version != filepath.Base(e.Version) {
		return false
	}
	st, err := os.Stat(filepath.Join(cache, e.Name, e.Version))
	return err == nil && st.IsDir()
}

func (c *Core) skillInstall(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SkillInstallRequest](r)
	if err != nil {
		return err
	}
	entries, err := skill.FetchIndex(r.Context(), c.httpClient(), req.URL)
	if err != nil {
		return skillRemoteErr(err)
	}
	var entry *skill.IndexEntry
	for i := range entries {
		if entries[i].Name == req.Name {
			entry = &entries[i]
			break
		}
	}
	if entry == nil {
		return notFound(fmt.Sprintf("skill %s", req.Name))
	}
	dir, err := skill.Install(r.Context(), c.httpClient(), skill.CacheDir(c.d.Home), *entry)
	if err != nil {
		return skillRemoteErr(err)
	}
	res := skill.Discover([]skill.Folder{{Path: dir, Source: skill.SourceCache}})
	res = skill.Filter(res, c.cfg().DisabledSkills)
	if len(res.Skills) == 0 {
		return &ValidationError{Message: "installed skill has no valid SKILL.md", Fields: []FieldError{{Path: "name", Reason: "invalid"}}}
	}
	return ok(w, http.StatusOK, res.Skills[0])
}
