// Package permission decides whether a tool call runs, is denied, or needs
// the user's approval, and keeps the pending requests and remembered
// approvals.
package permission

import "github.com/dhana0123/bellu-code/internal/core/config"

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

// evalLayer evaluates one rule set: the rule for the tool itself first, then
// the "*" rule.
func evalLayer(perms config.Permissions, tool, target string) (string, bool) {
	if r, has := perms[tool]; has {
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
