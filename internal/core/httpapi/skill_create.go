package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/google/jsonschema-go/jsonschema"
)

// skillNameRe is a skill name that is also a safe folder name.
var skillNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// SkillCreateRequest is the body of POST /api/skill.
type SkillCreateRequest struct {
	Name        string `json:"name" jsonschema:"Skill and folder name: letters, digits, dot, dash and underscore, at most 64"`
	Description string `json:"description,omitempty" jsonschema:"When the agent should use the skill; a placeholder when empty"`
	Scope       string `json:"scope,omitempty" jsonschema:"user writes ~/.config/bellu/skills (the default), project writes .bellu/skills of the project"`
}

func init() {
	declare(contract.Op{ID: "skill.create", Method: "POST", Path: "/api/skill", Request: SkillCreateRequest{},
		Response: map[int]any{201: skill.Info{}}, Errors: []int{400, 409},
		Refine: func(req, _ *jsonschema.Schema) {
			if p := req.Properties["scope"]; p != nil {
				p.Enum = []any{"user", "project"}
			}
		}})
}

// newSkillText is the SKILL.md a new skill starts with.
func newSkillText(name, description string) string {
	if description == "" {
		description = "Describe when the agent should use this skill."
	}
	return "---\nname: " + name + "\ndescription: " + yamlQuote(description) + "\n---\n# " + name + "\n\nDescribe the workflow and knowledge this skill provides.\n"
}

// skillCreate writes a new SKILL.md in the user's or the project's skill
// folder. It never replaces an existing skill folder.
func (c *Core) skillCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SkillCreateRequest](r)
	if err != nil {
		return err
	}
	if !skillNameRe.MatchString(req.Name) {
		return &ValidationError{Message: "name must be 1 to 64 letters, digits, dots, dashes or underscores", Fields: []FieldError{{Path: "name", Reason: "invalid"}}}
	}
	var root string
	switch req.Scope {
	case "", "user":
		if g := globalDir(c.d.Home); g != "" {
			root = filepath.Join(g, "skills")
		}
	case "project":
		if c.d.ProjectDir != "" {
			root = filepath.Join(c.d.ProjectDir, ".bellu", "skills")
		}
	default:
		return &ValidationError{Message: "scope must be user or project", Fields: []FieldError{{Path: "scope", Reason: "invalid"}}}
	}
	if root == "" {
		return &ValidationError{Message: "there is no folder for that scope", Fields: []FieldError{{Path: "scope", Reason: "unavailable"}}}
	}
	if _, loaded := c.loadedSkill(req.Name); loaded {
		return &codedError{code: CodeConflict, message: "a skill named " + req.Name + " already exists"}
	}
	dir := filepath.Join(root, req.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file := filepath.Join(dir, "SKILL.md")
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return &codedError{code: CodeConflict, message: "a skill named " + req.Name + " already exists"}
		}
		return err
	}
	_, werr := f.WriteString(newSkillText(req.Name, req.Description))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(file)
		return werr
	}
	for _, s := range skill.Filter(c.skillResult(), c.cfg().DisabledSkills).Skills {
		if filepath.Clean(s.Path) == file {
			return ok(w, http.StatusCreated, s)
		}
	}
	// Written, but a same-named skill of higher precedence hides it.
	return ok(w, http.StatusCreated, skill.Info{Name: req.Name, Path: file, Source: skill.SourceGlobal, Enabled: true})
}
