package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/skill"
)

func init() {
	declare(contract.Op{ID: "skill.list", Method: "GET", Path: "/api/skill",
		Response: map[int]any{200: skill.Result{}}})
}

// skillList lists the loaded skills and the warnings of skipped files.
func (c *Core) skillList(w http.ResponseWriter, r *http.Request) error {
	var res skill.Result
	if c.d.Skills != nil {
		res = c.d.Skills()
	} else {
		res = skill.Discover(skill.Folders(c.d.Home, c.d.ProjectDir, c.cfg().Skills))
	}
	if res.Skills == nil {
		res.Skills = []skill.Info{}
	}
	if res.Warnings == nil {
		res.Warnings = []skill.Warning{}
	}
	return ok(w, http.StatusOK, res)
}
