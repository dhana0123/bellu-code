// Package permission decides whether a tool call runs, is denied, or needs
// the user's approval, and keeps the pending requests and remembered
// approvals.
package permission

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// WildcardTool is the rule key that matches every tool.
const WildcardTool = "*"

// Match reports whether text matches the glob pattern. "*" matches any run of
// characters (including none and including "/" and spaces, so that command
// patterns like "git status*" work) and "?" matches exactly one character.
func Match(pattern, text string) bool {
	p, s := []rune(pattern), []rune(text)
	pi, si := 0, 0
	star, mark := -1, 0
	for si < len(s) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, si
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == s[si]):
			pi++
			si++
		case star >= 0:
			pi = star + 1
			mark++
			si = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// evalRule returns the action a single rule gives for target. For a pattern
// map the last matching pattern wins. ok is false when nothing matched.
func evalRule(r config.PermissionRule, target string) (action string, ok bool) {
	if r.Patterns == nil {
		if r.Action == "" {
			return "", false
		}
		return r.Action, true
	}
	for i := len(r.Patterns) - 1; i >= 0; i-- {
		if Match(r.Patterns[i].Pattern, target) {
			return r.Patterns[i].Action, true
		}
	}
	return "", false
}

// legacyNames maps a tool name to the name it had before. A rule set that
// has no rule under the current name uses the rule under the old one, so
// configs written for the old name keep working.
var legacyNames = map[string]string{"subagent": "task"}

// LegacyName returns the former name of a tool, or "" when it has none.
func LegacyName(tool string) string { return legacyNames[tool] }

// ruleFor returns the rule of a rule set for tool: the rule under its name,
// else the rule under its former name.
func ruleFor(perms config.Permissions, tool string) (config.PermissionRule, bool) {
	if r, has := perms[tool]; has {
		return r, true
	}
	if old := legacyNames[tool]; old != "" {
		r, has := perms[old]
		return r, has
	}
	return config.PermissionRule{}, false
}

// evalLayer evaluates one rule set: the rule for the tool itself first, then
// the "*" rule.
func evalLayer(perms config.Permissions, tool, target string) (string, bool) {
	if r, has := ruleFor(perms, tool); has {
		if a, ok := evalRule(r, target); ok {
			return a, true
		}
	}
	if tool != WildcardTool {
		if r, has := perms[WildcardTool]; has {
			if a, ok := evalRule(r, target); ok {
				return a, true
			}
		}
	}
	return "", false
}

// Evaluate returns the configured action for a tool call. Agent rules
// override global rules: the global rules are consulted only when no agent
// rule matches. With no matching rule the action is ask.
func Evaluate(global, agent config.Permissions, tool, target string) string {
	if a, ok := evalLayer(agent, tool, target); ok {
		return a
	}
	if a, ok := evalLayer(global, tool, target); ok {
		return a
	}
	return config.ActionAsk
}

// ExternalDirectory is the rule key for paths outside the project. It is not
// a tool: an allow rule under this key lifts the ask that a call on such a
// path otherwise gets. Only a rule written under this exact key counts; the
// "*" rule does not.
const ExternalDirectory = "external_directory"

// OutsideAllowed reports whether an explicit ExternalDirectory rule allows
// target. Agent rules are consulted first, then the global rules.
func OutsideAllowed(global, agent config.Permissions, target string) bool {
	for _, perms := range []config.Permissions{agent, global} {
		if r, has := perms[ExternalDirectory]; has {
			if a, ok := evalRule(r, target); ok {
				return a == config.ActionAllow
			}
		}
	}
	return false
}

// coversAll reports whether a pattern matches every target.
func coversAll(pattern string) bool {
	return pattern != "" && strings.Trim(pattern, "*") == ""
}

// ruleDenial tells how one rule treats a tool: covers is true when the rule
// gives an action for every target, denies is true when every action it
// gives is deny.
func ruleDenial(r config.PermissionRule) (covers, denies bool) {
	if r.Patterns == nil {
		if r.Action == "" {
			return false, true
		}
		return true, r.Action == config.ActionDeny
	}
	start := 0
	for i, p := range r.Patterns {
		if coversAll(p.Pattern) {
			covers, start = true, i
		}
	}
	if !covers {
		start = 0
	}
	// With a catch-all pattern only it and the later patterns can decide;
	// without one every pattern can.
	for _, p := range r.Patterns[start:] {
		if p.Action != config.ActionDeny {
			return covers, false
		}
	}
	return covers, true
}

// layerDenial applies ruleDenial to one rule set the way evalLayer reads it:
// the tool's own rule, then the "*" rule for the targets it leaves open.
func layerDenial(perms config.Permissions, tool string) (covers, denies bool) {
	denies = true
	if r, has := ruleFor(perms, tool); has {
		c, d := ruleDenial(r)
		if c {
			return true, d
		}
		denies = d
	}
	if tool != WildcardTool {
		if r, has := perms[WildcardTool]; has {
			c, d := ruleDenial(r)
			return c, denies && d
		}
	}
	return false, denies
}

// DeniesAll reports whether the rules deny tool for every possible target,
// so that the tool need not be offered at all. Agent rules are read first;
// the global rules decide the targets the agent rules leave open. With no
// rule for some target the action is ask, so the result is false.
func DeniesAll(global, agent config.Permissions, tool string) bool {
	c, d := layerDenial(agent, tool)
	if !d {
		return false
	}
	if c {
		return true
	}
	c, d = layerDenial(global, tool)
	return c && d
}
