package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/google/jsonschema-go/jsonschema"
)

// SkillName is the tool name the model calls.
const SkillName = "skill"

// SkillBody is a loaded skill.
type SkillBody struct {
	Name string
	// Directory is the folder holding SKILL.md and the skill's resources.
	Directory string
	// Body is the SKILL.md text after the front matter.
	Body string
}

// SkillSource looks skills up by name. The skill package implements it.
type SkillSource interface {
	Skill(name string) (SkillBody, bool)
}

// Skill returns the body of a named skill.
type Skill struct {
	source SkillSource
}

// NewSkill builds the skill tool on a source.
func NewSkill(source SkillSource) *Skill { return &Skill{source: source} }

func (*Skill) Name() string { return SkillName }

func (*Skill) Description() string {
	return "Load a specialized skill's instructions and resources into the current conversation when the task at hand matches its description.\n\n" +
		"The skill name must match an available skill or a skill explicitly referenced by the user."
}

func (*Skill) InputSchema() *jsonschema.Schema {
	one := 1
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"name": {Type: "string", MinLength: &one, Description: "The name of an available skill or a skill explicitly referenced by the user"},
		},
		Required: []string{"name"},
	}
}

func (*Skill) Target(json.RawMessage) (Target, error) { return Target{}, nil }

func (s *Skill) Run(_ context.Context, call Call) (Result, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if s.source == nil {
		return ErrorResult("Unable to load skill %s", in.Name), nil
	}
	sk, ok := s.source.Skill(strings.TrimSpace(in.Name))
	if !ok {
		return ErrorResult("Unable to load skill %s: no skill with that name", in.Name), nil
	}
	text := fmt.Sprintf("<skill name=%q directory=%q>\n%s\n</skill>", sk.Name, sk.Directory, strings.TrimSpace(sk.Body))
	return Result{Text: text, Metadata: map[string]any{"name": sk.Name, "directory": sk.Directory}}, nil
}

// enabledSkills serves the skills of a discovery that are not turned off.
type enabledSkills struct {
	list     func() skill.Result
	disabled func() []string
}

// NewEnabledSkills returns a SkillSource over list that hides every skill
// named by disabled; looking one up fails as not found.
func NewEnabledSkills(list func() skill.Result, disabled func() []string) SkillSource {
	return enabledSkills{list: list, disabled: disabled}
}

func (e enabledSkills) Skill(name string) (SkillBody, bool) {
	var off []string
	if e.disabled != nil {
		off = e.disabled()
	}
	for _, k := range skill.Enabled(e.list(), off) {
		if k.Name == name {
			return SkillBody{Name: k.Name, Directory: filepath.Dir(k.Path), Body: k.Content}, true
		}
	}
	return SkillBody{}, false
}
