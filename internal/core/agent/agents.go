// Package agent builds provider requests for the selected agent and runs
// the Agent_Loop. This file defines the built-in and configured agents.
package agent

import (
	"embed"
	"errors"
	"fmt"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
)

// The prompts folder holds one prompt per built-in agent and optional
// variants named <agent>.<family>.txt (see promptFor).
//
//go:embed prompts/*.txt
var promptFS embed.FS

// Built-in agent names.
const (
	Build   = "build"
	Plan    = "plan"
	General = "general"
	Explore = "explore"
	Seek    = "seek"
)

// Agent modes.
const (
	ModeSubagent = "subagent"
	ModePrimary  = "primary"
	ModeAll      = "all"
)

// DefaultTools are the built-in tool names, in the order they are offered.
// It matches tool.BuiltinNames; a name without a registered tool is simply
// never on offer.
var DefaultTools = []string{
	"read", "list", "glob", "grep",
	"write", "edit", "patch",
	"shell", "webfetch", "websearch", "seek",
	"findings", "sbom", "graph",
	"todo", "question", "skill", "subagent", "worktree", "schedule", "artifact", "codemode",
}

// planDenied are the built-in tools the plan agent does not get.
var planDenied = []string{"write", "edit", "patch", "shell"}

func deny() config.PermissionRule  { return config.PermissionRule{Action: config.ActionDeny} }
func allow() config.PermissionRule { return config.PermissionRule{Action: config.ActionAllow} }

// securityReadRules give an agent the read side of the security tools: the
// sbom and graph tools, and findings list and get.
func securityReadRules(m config.Permissions, writes string) config.Permissions {
	m["sbom"], m["graph"] = allow(), allow()
	// The last matching pattern wins: the catch-all first, then read.
	m["findings"] = config.PermissionRule{Patterns: []config.PatternRule{
		{Pattern: "*", Action: writes},
		{Pattern: "read", Action: config.ActionAllow},
	}}
	return m
}

// askUserRules let the build agent ask the user questions without a
// permission prompt first. It reads findings, the SBOM and the graph freely and
// asks before it changes a finding or starts a rescan.
func askUserRules() config.Permissions {
	return securityReadRules(config.Permissions{"question": allow()}, config.ActionAsk)
}

// planRules let the plan agent ask questions and read the security tools; it
// never gets findings update or rescan.
func planRules() config.Permissions {
	return securityReadRules(config.Permissions{"question": allow()}, config.ActionDeny)
}

// generalRules keep the general subagent from asking the user questions and
// from starting subagents of its own. It reads the security tools and asks
// before it changes a finding.
func generalRules() config.Permissions {
	return securityReadRules(config.Permissions{
		"question": deny(),
		"subagent": deny(),
	}, config.ActionAsk)
}

// seekRules allow the seek tool and the read side of the security tools: no
// files, no shell, no questions and no subagents of its own.
func seekRules() config.Permissions {
	return securityReadRules(config.Permissions{
		permission.WildcardTool: deny(),
		"seek":                  allow(),
	}, config.ActionDeny)
}

// exploreRules deny every tool, then open the read-only search tools and
// paths outside the project. Reading an env file asks, except for examples.
func exploreRules() config.Permissions {
	return securityReadRules(config.Permissions{
		permission.WildcardTool: deny(),
		"shell":                 allow(),
		"grep":                  allow(),
		"glob":                  allow(),
		"list":                  allow(),
		"webfetch":              allow(),
		"websearch":             allow(),
		"read": {Patterns: []config.PatternRule{
			{Pattern: "*", Action: config.ActionAllow},
			{Pattern: "*.env", Action: config.ActionAsk},
			{Pattern: "*.env.*", Action: config.ActionAsk},
			{Pattern: "*.env.example", Action: config.ActionAllow},
		}},
		"subagent":                   deny(),
		permission.ExternalDirectory: allow(),
	}, config.ActionDeny)
}

// ErrUnknownAgent is returned when an agent name is not defined or is disabled.
var ErrUnknownAgent = errors.New("agent: unknown agent")

// Agent is a resolved agent definition.
type Agent struct {
	Name string
	// Label is the name the UI shows; the Name stays the id.
	Label       string
	Description string
	Mode        string
	Prompt      string
	// PromptFile is the name of the embedded prompt the agent uses
	// (prompts/<PromptFile>.txt); it selects the model family variants.
	// It is empty when the prompt is set in the config.
	PromptFile string
	Model      string // "provider/model", empty to use the session model
	Steps      int    // 0 = no agent specific limit
	Hidden     bool
	Color      string
	Builtin    bool
	// Tools holds the per-tool enabled flag. A built-in tool that is absent
	// is enabled for build-like agents and disabled when listed false.
	// A tool that is not a built-in tool (an MCP tool) is enabled unless it
	// is listed false.
	Tools       map[string]bool
	Permissions config.Permissions
	// Requires names a tool the agent cannot work without; while that tool
	// is not on offer the agent is not offered as a subagent.
	Requires string
}

// ToolEnabled reports whether the named tool is enabled for the agent. A
// tool listed false is off, and so is a tool the agent's rules deny for
// every target, MCP tools included. A tool without a flag of its own uses
// the flag of its former name ("task" for "subagent").
func (a Agent) ToolEnabled(name string) bool {
	v, ok := a.Tools[name]
	if !ok {
		if old := permission.LegacyName(name); old != "" {
			v, ok = a.Tools[old]
		}
	}
	if ok && !v {
		return false
	}
	return !permission.DeniesAll(nil, a.Permissions, name)
}

// EnabledTools returns the names from available that are enabled for the
// agent, keeping the order of available and dropping duplicates.
func (a Agent) EnabledTools(available []string) []string {
	seen := make(map[string]bool, len(available))
	out := make([]string, 0, len(available))
	for _, n := range available {
		if seen[n] || !a.ToolEnabled(n) {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func prompt(name string) string {
	b, err := promptFS.ReadFile("prompts/" + name + ".txt")
	if err != nil {
		panic(err) // embedded at build time
	}
	return string(b)
}

func builtins() map[string]Agent {
	plan := map[string]bool{}
	for _, t := range planDenied {
		plan[t] = false
	}
	return map[string]Agent{
		Build: {
			Name:        Build,
			Label:       "Secure Build",
			Description: "Default agent with all tools enabled",
			Mode:        ModePrimary,
			Prompt:      prompt(Build),
			PromptFile:  Build,
			Builtin:     true,
			Tools:       map[string]bool{},
			Permissions: askUserRules(),
		},
		Plan: {
			Name:        Plan,
			Label:       "Secure Plan",
			Description: "Read-only agent that studies the project and writes a plan",
			Mode:        ModePrimary,
			Prompt:      prompt(Plan),
			PromptFile:  Plan,
			Builtin:     true,
			Tools:       plan,
			Permissions: planRules(),
		},
		General: {
			Name:        General,
			Description: "Subagent for research and multi-step work with the full tool set. Start several at once to run independent pieces of work in parallel.",
			Mode:        ModeSubagent,
			Prompt:      prompt(General),
			PromptFile:  General,
			Builtin:     true,
			Tools:       map[string]bool{},
			Permissions: generalRules(),
		},
		Explore: {
			Name:        Explore,
			Description: "Fast read-only subagent for finding files by name, searching code for terms and answering questions about how the code works. Say how thorough it should be: quick, medium or very thorough.",
			Mode:        ModeSubagent,
			Prompt:      prompt(Explore),
			PromptFile:  Explore,
			Builtin:     true,
			Tools:       map[string]bool{},
			Permissions: exploreRules(),
		},
		Seek: {
			Name:        Seek,
			Description: "Security subagent: finds known CVEs and the commits that fixed them for the weaknesses a task may introduce. Run it before writing or reviewing security-sensitive code (input handling, queries, shell commands, file paths, auth, crypto, parsers) and describe the code or task in the prompt.",
			Mode:        ModeSubagent,
			Prompt:      prompt(Seek),
			PromptFile:  Seek,
			Builtin:     true,
			Steps:       4,
			Tools:       map[string]bool{},
			Permissions: seekRules(),
			Requires:    "seek",
		},
	}
}

// Agents resolves the built-in agents and the agents of cfg. Config entries
// with the name of a built-in agent override only the fields they set; tool
// flags are merged over the built-in flags. Disabled agents are left out.
func Agents(cfg config.Config) map[string]Agent {
	all := builtins()
	for name, c := range cfg.Agents {
		a, ok := all[name]
		if !ok {
			a = Agent{Name: name, Mode: ModeAll, Prompt: prompt(Build), PromptFile: Build, Tools: map[string]bool{}}
		}
		if c.Prompt != "" {
			a.Prompt, a.PromptFile = c.Prompt, ""
		}
		if c.Label != "" {
			a.Label = c.Label
		}
		if c.Description != "" {
			a.Description = c.Description
		}
		if c.Mode != "" {
			a.Mode = c.Mode
		}
		if c.Model != "" {
			a.Model = c.Model
		}
		if c.Steps > 0 {
			a.Steps = c.Steps
		}
		if c.Hidden != nil {
			a.Hidden = *c.Hidden
		}
		if c.Color != "" {
			a.Color = c.Color
		}
		tools := make(map[string]bool, len(a.Tools)+len(c.Tools))
		for k, v := range a.Tools {
			tools[k] = v
		}
		for k, v := range c.Tools {
			tools[k] = v
		}
		a.Tools = tools
		if len(c.Permissions) > 0 {
			perms := make(config.Permissions, len(a.Permissions)+len(c.Permissions))
			for k, v := range a.Permissions {
				perms[k] = v
			}
			for k, v := range c.Permissions {
				perms[k] = v
			}
			a.Permissions = perms
		}
		if c.Disabled != nil && *c.Disabled {
			delete(all, name)
			continue
		}
		all[name] = a
	}
	return all
}

// Names returns the agent names of a set in sorted order.
func Names(agents map[string]Agent) []string {
	out := make([]string, 0, len(agents))
	for n := range agents {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Resolve returns the named agent. An empty name selects cfg.DefaultAgent,
// then "build".
func Resolve(cfg config.Config, name string) (Agent, error) {
	if name == "" {
		name = cfg.DefaultAgent
	}
	if name == "" {
		name = Build
	}
	a, ok := Agents(cfg)[name]
	if !ok {
		return Agent{}, fmt.Errorf("%w: %q", ErrUnknownAgent, name)
	}
	return a, nil
}

// Subagents returns the agents the subagent tool may start, sorted by name.
func Subagents(cfg config.Config) []Agent {
	all := Agents(cfg)
	var out []Agent
	for _, n := range Names(all) {
		if m := all[n].Mode; m == ModeSubagent || m == ModeAll {
			out = append(out, all[n])
		}
	}
	return out
}
