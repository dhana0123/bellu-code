package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/skill"
)

func init() {
	declare(contract.Op{ID: "skill.list", Method: "GET", Path: "/api/skill",
		Response: map[int]any{200: skill.Result{}}})
	declare(contract.Op{ID: "skill.update", Method: "PATCH", Path: "/api/skill/{name}", Request: SkillUpdateRequest{},
		Response: map[int]any{200: skill.Info{}}, Errors: []int{400, 404}})
}

// SkillUpdateRequest turns a skill on or off.
type SkillUpdateRequest struct {
	Enabled bool `json:"enabled"`
}

// skillUpdate adds the skill to or removes it from disabled_skills in the user
// config file and answers with the skill as skill.list shows it afterwards.
func (c *Core) skillUpdate(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	req, err := DecodeBody[SkillUpdateRequest](r)
	if err != nil {
		return err
	}
	if !c.skillLoaded(name) {
		return notFound("skill " + name)
	}
	off := skill.SetEnabled(c.cfg().DisabledSkills, name, req.Enabled)
	if err := c.patchConfig(ConfigPatch{"disabled_skills": off}); err != nil {
		return err
	}
	for _, s := range skill.Filter(c.skillResult(), c.cfg().DisabledSkills).Skills {
		if s.Name == name {
			return ok(w, http.StatusOK, s)
		}
	}
	return notFound("skill " + name)
}

func (c *Core) skillLoaded(name string) bool {
	for _, s := range c.skillResult().Skills {
		if s.Name == name {
			return true
		}
	}
	return false
}

// skillList lists the loaded skills and the warnings of skipped files.
func (c *Core) skillList(w http.ResponseWriter, r *http.Request) error {
	res := c.skillResult()
	res = skill.Filter(res, c.cfg().DisabledSkills)
	if res.Skills == nil {
		res.Skills = []skill.Info{}
	}
	if res.Warnings == nil {
		res.Warnings = []skill.Warning{}
	}
	return ok(w, http.StatusOK, res)
}
