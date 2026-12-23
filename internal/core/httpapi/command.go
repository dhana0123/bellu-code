package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/command"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/mcp"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/skill"
	"github.com/google/jsonschema-go/jsonschema"
)

// Sources of a command entry.
const (
	CommandSourceBuiltin = "builtin"
	CommandSourceSkill   = "skill"
	CommandSourceMCP     = "mcp"
	CommandSourceFile    = "file"
	CommandSourceConfig  = "config"
)

// mcpPromptFailed is the fixed answer when an MCP prompt cannot be fetched.
// It never carries text from the server or the connection.
const mcpPromptFailed = "MCP prompt could not be retrieved"

// CommandInfo is one slash command of command.list.
type CommandInfo struct {
	Name        string `json:"name" jsonschema:"Command name; an MCP prompt is <server>:<prompt>"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source" jsonschema:"builtin, skill, mcp, file or config"`
	Hint        string `json:"hint,omitempty" jsonschema:"Argument hint shown after the name"`
	Plugin      string `json:"plugin,omitempty" jsonschema:"Plugin that provides the skill behind the command"`
}

// CommandListQuery is the query of GET /api/command.
type CommandListQuery struct {
	Session string `json:"session,omitempty" jsonschema:"Session id whose folder supplies the project commands; defaults to the project folder"`
}

// SkillActivateRequest is the body of POST /api/session/{id}/skill.
type SkillActivateRequest struct {
	Name            string  `json:"name" jsonschema:"Name of an enabled skill"`
	Arguments       string  `json:"arguments,omitempty" jsonschema:"Text added after the skill body"`
	Delivery        string  `json:"delivery,omitempty" jsonschema:"While a turn runs: steer (default) joins it at its next step, queue starts a turn after it completes"`
	ReasoningEffort *string `json:"reasoning_effort,omitempty" jsonschema:"Reasoning effort for this prompt: off, low, medium or high. Omitted: medium for reasoning models"`
}

// CommandRunRequest is the body of POST /api/session/{id}/command.
type CommandRunRequest struct {
	Name            string            `json:"name" jsonschema:"Command name from command.list"`
	Arguments       string            `json:"arguments,omitempty" jsonschema:"Text that replaces $ARGUMENTS in the template, or is appended"`
	Delivery        string            `json:"delivery,omitempty" jsonschema:"While a turn runs: steer (default) joins it at its next step, queue starts a turn after it completes"`
	Agent           string            `json:"agent,omitempty" jsonschema:"Agent for the turn; overrides the agent of the command"`
	Model           *session.ModelRef `json:"model,omitempty" jsonschema:"Model for the turn; overrides the model of the command"`
	ReasoningEffort *string           `json:"reasoning_effort,omitempty" jsonschema:"Reasoning effort for this prompt: off, low, medium or high. Omitted: medium for reasoning models"`
}

func init() {
	nameRequired := func(req, _ *jsonschema.Schema) {
		one := 1
		req.Properties["name"].MinLength = &one
		deliveryEnum(req)
	}
	declare(
		contract.Op{ID: "command.list", Method: "GET", Path: "/api/command", Query: CommandListQuery{},
			Response: map[int]any{200: DataList[CommandInfo]{}}, Errors: []int{400, 404}},
		contract.Op{ID: "session.skill", Method: "POST", Path: "/api/session/{id}/skill", Request: SkillActivateRequest{},
			Response: map[int]any{202: PromptAccepted{}}, Errors: []int{400, 404, 409}, Refine: nameRequired},
		contract.Op{ID: "session.command", Method: "POST", Path: "/api/session/{id}/command", Request: CommandRunRequest{},
			Response: map[int]any{202: PromptAccepted{}}, Errors: []int{400, 404, 409, 502}, Refine: nameRequired},
	)
}

// composeSkillMessage is the user message of a skill activation: the skill
// body, then the arguments after it.
func composeSkillMessage(body, args string) string {
	if strings.TrimSpace(args) == "" {
		return body
	}
	return body + "\n\n" + args
}

// sessionFolder is the folder of a session, or the project folder.
func (c *Core) sessionFolder(sess session.Session) string { return c.sessionRoot(sess) }

// commandEntries merges every command source, lowest precedence first:
// built-in, skills, MCP prompts, global then project command files, config.
func (c *Core) commandEntries(ctx context.Context, folder string) []command.Entry {
	cfg := c.cfg()
	var skills []command.Entry
	for _, s := range skill.Enabled(c.skillResult(), cfg.DisabledSkills) {
		skills = append(skills, command.Entry{Name: s.Name, Description: s.Description, Source: CommandSourceSkill, Plugin: s.Plugin})
	}
	var prompts []command.Entry
	if c.d.MCP != nil {
		for _, p := range c.d.MCP.Prompts(ctx) {
			hint := ""
			for _, a := range p.Arguments {
				hint += "<" + a + "> "
			}
			prompts = append(prompts, command.Entry{Name: p.Server + ":" + p.Name, Description: p.Description,
				Source: CommandSourceMCP, Hint: strings.TrimSpace(hint)})
		}
	}
	var global, project []command.Entry
	if g := globalDir(c.d.Home); g != "" {
		global, _ = command.LoadDir(filepath.Join(g, "commands"))
	}
	if folder != "" {
		project, _ = command.LoadDir(filepath.Join(folder, ".bellu", "commands"))
	}
	var fromCfg []command.Entry
	for name, d := range cfg.Commands {
		fromCfg = append(fromCfg, command.Entry{Name: name, Description: d.Description, Source: CommandSourceConfig,
			Template: d.Template, Agent: d.Agent, Model: d.Model, Subagent: d.Subagent})
	}
	return command.Merge(command.Builtins(), skills, prompts, global, project, fromCfg)
}

func (c *Core) commandList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[CommandListQuery](r)
	if err != nil {
		return err
	}
	folder := c.d.ProjectDir
	if q.Session != "" {
		sess, err := c.d.Store.GetSession(r.Context(), q.Session)
		if err != nil {
			return err
		}
		folder = c.sessionFolder(sess)
	}
	entries := c.commandEntries(r.Context(), folder)
	out := make([]CommandInfo, len(entries))
	for i, e := range entries {
		out[i] = CommandInfo{Name: e.Name, Description: e.Description, Source: e.Source, Hint: e.Hint, Plugin: e.Plugin}
	}
	return ok(w, http.StatusOK, list(out))
}

// activateSkill submits the body of an enabled skill plus the arguments.
func (c *Core) activateSkill(ctx context.Context, sess session.Session, name, args string, req PromptRequest) (PromptAccepted, error) {
	for _, s := range skill.Enabled(c.skillResult(), c.cfg().DisabledSkills) {
		if s.Name == name {
			req.Text = composeSkillMessage(s.Content, args)
			return c.submitPrompt(ctx, sess, req)
		}
	}
	return PromptAccepted{}, &codedError{code: CodeNotFound, message: "skill not found"}
}

func (c *Core) sessionSkill(w http.ResponseWriter, r *http.Request) error {
	sess, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	req, err := DecodeBody[SkillActivateRequest](r)
	if err != nil {
		return err
	}
	acc, err := c.activateSkill(r.Context(), sess, req.Name, req.Arguments, PromptRequest{Delivery: req.Delivery, ReasoningEffort: req.ReasoningEffort})
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, acc)
}

func (c *Core) sessionCommand(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	sess, err := c.d.Store.GetSession(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	req, err := DecodeBody[CommandRunRequest](r)
	if err != nil {
		return err
	}
	var entry *command.Entry
	for _, e := range c.commandEntries(ctx, c.sessionFolder(sess)) {
		if e.Name == req.Name {
			e := e
			entry = &e
			break
		}
	}
	if entry == nil {
		return &codedError{code: CodeNotFound, message: "command not found"}
	}
	pr := PromptRequest{Delivery: req.Delivery, Agent: req.Agent, Model: req.Model, ReasoningEffort: req.ReasoningEffort}
	if pr.Agent == "" {
		pr.Agent = entry.Agent
	}
	if pr.Model == nil && entry.Model != "" {
		if p, m, valid := splitRef(entry.Model); valid {
			pr.Model = &session.ModelRef{ProviderID: p, ModelID: m}
		}
	}
	var acc PromptAccepted
	switch entry.Source {
	case CommandSourceSkill:
		acc, err = c.activateSkill(ctx, sess, entry.Name, req.Arguments, pr)
	case CommandSourceMCP:
		pr.Text, err = c.mcpPromptText(ctx, entry.Name, req.Arguments)
		if err == nil {
			acc, err = c.submitPrompt(ctx, sess, pr)
		}
	default:
		pr.Text = command.Expand(entry.Template, req.Arguments)
		acc, err = c.submitPrompt(ctx, sess, pr)
	}
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, acc)
}

// mcpPromptText calls prompts/get for "<server>:<prompt>" and joins the
// returned messages. A failure answers 502 with a fixed message.
func (c *Core) mcpPromptText(ctx context.Context, name, args string) (string, error) {
	server, prompt, _ := strings.Cut(name, ":")
	if c.d.MCP == nil {
		return "", &codedError{code: CodeNotFound, message: "command not found"}
	}
	var info *mcp.PromptInfo
	for _, p := range c.d.MCP.Prompts(ctx) {
		if p.Server == server && p.Name == prompt {
			p := p
			info = &p
			break
		}
	}
	if info == nil {
		return "", &codedError{code: CodeNotFound, message: "command not found"}
	}
	msgs, err := c.d.MCP.GetPrompt(ctx, server, prompt, mcp.MapPromptArgs(info.Arguments, args))
	if err != nil {
		return "", &codedError{code: CodeBadGateway, message: mcpPromptFailed}
	}
	texts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		texts = append(texts, m.Text)
	}
	return strings.Join(texts, "\n\n"), nil
}
