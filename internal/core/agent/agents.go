// Package agent builds provider requests for the selected agent and runs
// the Agent_Loop. This file defines the built-in and configured agents.
package agent

import (
	"embed"
	"errors"
	"fmt"
	"sort"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

//go:embed prompts/build.txt prompts/plan.txt
var promptFS embed.FS

// Built-in agent names.
const (
	Build = "build"
	Plan  = "plan"
)

// Agent modes.
const (
	ModeSubagent = "subagent"
	ModePrimary  = "primary"
	ModeAll      = "all"
)

// DefaultTools are the built-in tool names, in the order they are offered.
var DefaultTools = []string{
	"read", "list", "glob", "grep",
	"write", "edit", "patch",
	"shell", "webfetch",
	"todo", "skill", "task",
}

// planDenied are the built-in tools the plan agent does not get.
var planDenied = []string{"write", "edit", "patch", "shell"}

// ErrUnknownAgent is returned when an agent name is not defined or is disabled.
var ErrUnknownAgent = errors.New("agent: unknown agent")

// Agent is a resolved agent definition.
type Agent struct {
	Name        string
	Description string
	Mode        string
	Prompt      string
	Model       string // "provider/model", empty to use the session model
	Steps       int    // 0 = no agent specific limit
	Hidden      bool
	Color       string
	Builtin     bool
	// Tools holds the per-tool enabled flag. A built-in tool that is absent
	// is enabled for build-like agents and disabled when listed false.
	// A tool that is not a built-in tool (an MCP tool) is enabled unless it
	// is listed false.
	Tools       map[string]bool
	Permissions config.Permissions
}

// ToolEnabled reports whether the named tool is enabled for the agent.
func (a Agent) ToolEnabled(name string) bool {
	if v, ok := a.Tools[name]; ok {
		return v
	}
	return true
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
			Description: "Default agent with all tools enabled",
			Mode:        ModePrimary,
			Prompt:      prompt(Build),
			Builtin:     true,
			Tools:       map[string]bool{},
		},
		Plan: {
			Name:        Plan,
			Description: "Read-only agent that studies the project and writes a plan",
			Mode:        ModePrimary,
			Prompt:      prompt(Plan),
			Builtin:     true,
			Tools:       plan,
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
			a = Agent{Name: name, Mode: ModeAll, Prompt: prompt(Build), Tools: map[string]bool{}}
		}
		if c.Prompt != "" {
			a.Prompt = c.Prompt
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

// Subagents returns the agents the task tool may start, sorted by name.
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
