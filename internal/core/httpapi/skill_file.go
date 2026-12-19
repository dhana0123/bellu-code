package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/skill"
)

// skillFileMaxBytes is the largest skill file the app reads or saves.
const skillFileMaxBytes = 1 << 20

// SkillFile is the whole text of a skill's file, front matter included.
type SkillFile struct {
	Path     string `json:"path"`
	Text     string `json:"text"`
	Editable bool   `json:"editable" jsonschema:"False for installed and plugin skills"`
	// SaveTo is where a save writes when it is not Path: a built-in skill is
	// saved as the user's own copy, which then replaces it.
	SaveTo string `json:"save_to,omitempty" jsonschema:"File a save creates when it differs from path, e.g. the user's copy of a built-in skill"`
}

// SkillFileUpdate replaces the text of a skill's file.
type SkillFileUpdate struct {
	Text string `json:"text" jsonschema:"The new file text, front matter included"`
}

func init() {
	declare(
		contract.Op{ID: "skill.file.get", Method: "GET", Path: "/api/skill/{name}/file",
			Response: map[int]any{200: SkillFile{}}, Errors: []int{404}},
		contract.Op{ID: "skill.file.update", Method: "PUT", Path: "/api/skill/{name}/file", Request: SkillFileUpdate{},
			Response: map[int]any{200: skill.Info{}}, Errors: []int{400, 403, 404, 413}, MaxBody: skillFileMaxBytes + 4096},
	)
}

// loadedSkill finds a skill of the current discovery by name.
func (c *Core) loadedSkill(name string) (skill.Info, bool) {
	for _, s := range skill.Filter(c.skillResult(), c.cfg().DisabledSkills).Skills {
		if s.Name == name {
			return s, true
		}
	}
	return skill.Info{}, false
}

// saveTarget is the file a save of s writes: its own file, or for a built-in
// skill a copy in the user's skill folder. Empty when s cannot be saved.
func (c *Core) saveTarget(s skill.Info) string {
	if skill.Editable(s) {
		return s.Path
	}
	if s.Source == skill.SourceBuiltin && c.d.Home != "" {
		return filepath.Join(globalDir(c.d.Home), "skills", s.Name, "SKILL.md")
	}
	return ""
}

// builtinFileText is the SKILL.md text of a built-in skill: front matter and body.
func builtinFileText(s skill.Info) string {
	return "---\nname: " + s.Name + "\ndescription: " + yamlQuote(s.Description) + "\n---\n" + s.Content
}

// yamlQuote writes a description as a double-quoted YAML scalar.
func yamlQuote(v string) string {
	b, _ := json.Marshal(v) // a JSON string is a valid double-quoted YAML scalar
	return string(b)
}

func (c *Core) skillFileGet(w http.ResponseWriter, r *http.Request) error {
	s, found := c.loadedSkill(r.PathValue("name"))
	if !found {
		return notFound("skill " + r.PathValue("name"))
	}
	target := c.saveTarget(s)
	out := SkillFile{Path: s.Path, Editable: target != ""}
	if target != s.Path {
		out.SaveTo = target
	}
	if s.Source == skill.SourceBuiltin {
		out.Text = builtinFileText(s)
		return ok(w, http.StatusOK, out)
	}
	if !skill.Editable(s) {
		// Built-in skills have no file; show what the agent sees.
		out.Text = s.Content
		if data, err := os.ReadFile(s.Path); err == nil && len(data) <= skillFileMaxBytes {
			out.Text = string(data)
		}
		return ok(w, http.StatusOK, out)
	}
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return notFound("skill file")
	}
	if len(data) > skillFileMaxBytes {
		return &codedError{code: CodePayloadTooLarge, message: "skill file is larger than 1 MiB"}
	}
	out.Text = string(data)
	return ok(w, http.StatusOK, out)
}

// skillFileUpdate writes the new text over the skill's own file. The path
// comes from discovery, never from the request. The text must load as a
// skill; it is written to a temporary file first and renamed into place.
func (c *Core) skillFileUpdate(w http.ResponseWriter, r *http.Request) error {
	s, found := c.loadedSkill(r.PathValue("name"))
	if !found {
		return notFound("skill " + r.PathValue("name"))
	}
	target := c.saveTarget(s)
	if target == "" {
		return &codedError{code: CodeForbidden, message: "this skill cannot be edited here"}
	}
	req, err := DecodeBody[SkillFileUpdate](r)
	if err != nil {
		return err
	}
	if len(req.Text) > skillFileMaxBytes {
		return &codedError{code: CodePayloadTooLarge, message: "skill file is larger than 1 MiB"}
	}
	if err := skill.CheckFile([]byte(req.Text)); err != nil {
		return &ValidationError{Message: "the skill could not be read: " + err.Error(), Fields: []FieldError{{Path: "text", Reason: err.Error()}}}
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(target); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".skill-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.WriteString(req.Text)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), mode)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), target)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return werr
	}
	// The name may have changed with the front matter; find the skill by its file.
	for _, n := range skill.Filter(c.skillResult(), c.cfg().DisabledSkills).Skills {
		if n.Path == target {
			return ok(w, http.StatusOK, n)
		}
	}
	return notFound("skill " + s.Name)
}
