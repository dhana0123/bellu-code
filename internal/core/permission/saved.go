package permission

import (
	"context"
	"errors"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// Event types of saved approvals.
const (
	EventRuleSaved   = event.TypePermissionRuleSaved
	EventRuleRemoved = event.TypePermissionRuleRemoved
)

// ErrConflict means an edit would duplicate another saved rule of the project.
var ErrConflict = errors.New("a saved approval with this tool and pattern already exists")

// AnyTool is the tool of a saved approval that covers every tool. Saved with
// the pattern "*" it approves every call in the project ("Allow all in
// project"); a path outside the project still asks, as it needs an exact
// saved path.
const AnyTool = "*"

// Rule is one saved approval of a project, written by an allow-always reply.
type Rule struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	Tool        string `json:"tool"`
	Pattern     string `json:"pattern"`
	TimeCreated int64  `json:"time_created"`
	TimeUpdated int64  `json:"time_updated"`
}

// RuleStore persists saved approvals. The session store implements it.
type RuleStore interface {
	// ListRules returns the rules of a project; "" lists every project.
	ListRules(ctx context.Context, projectID string) ([]Rule, error)
	// AddRules stores one rule per pattern; existing identical rows are kept.
	// It returns the rows of the given patterns.
	AddRules(ctx context.Context, projectID, tool string, patterns []string) ([]Rule, error)
	// UpdateRule edits a rule; ErrNotFound or ErrConflict.
	UpdateRule(ctx context.Context, id string, tool, pattern *string) (Rule, error)
	// DeleteRule removes a rule and returns it; ErrNotFound.
	DeleteRule(ctx context.Context, id string) (Rule, error)
}

// ReplyInput is a reply with optional feedback (reject only).
type ReplyInput struct {
	Value    string
	Feedback string
}

// MaxFeedback is the longest feedback text a reject may carry.
const MaxFeedback = 4000

// Verdict is the result of CheckVerdict: the decision plus the feedback of a
// reject, which the model sees as the call's result.
type Verdict struct {
	Decision Decision
	Feedback string
	// Unasked marks a Rejected verdict of a NoAsk check: the rules said ask.
	Unasked bool
}

// shellArity says how many leading words of a command name what is approved
// by allow-always. Commands not listed use 1. Our own table: tools with
// subcommands take 2, nested subcommands take 3.
var shellArity = map[string]int{
	"git": 2, "go": 2, "npm": 2, "pnpm": 2, "yarn": 2, "bun": 2, "deno": 2, "npx": 2,
	"cargo": 2, "rustup": 2, "docker": 2, "podman": 2, "kubectl": 2, "helm": 2,
	"gh": 2, "pip": 2, "pip3": 2, "uv": 2, "poetry": 2, "brew": 2, "apt": 2, "apt-get": 2,
	"dotnet": 2, "mvn": 2, "gradle": 2, "terraform": 2, "aws": 2, "gcloud": 2, "az": 2,
	"systemctl": 2, "make": 2, "just": 2, "composer": 2, "bundle": 2, "rails": 2,
	"git remote": 3, "git stash": 3, "git submodule": 3, "git worktree": 3, "git config": 3,
	"npm run": 3, "npm exec": 3, "pnpm run": 3, "pnpm exec": 3, "yarn run": 3, "bun run": 3,
	"docker compose": 3, "kubectl config": 3, "gh pr": 3, "gh issue": 3, "gh repo": 3,
	"go mod": 3, "cargo clippy": 2, "uv pip": 3, "aws s3": 3,
}

// SplitCommands splits a shell line into its commands at &&, ||, ;, | and
// newlines. Quoted text is not split. Empty commands are dropped.
func SplitCommands(line string) []string {
	var (
		out   []string
		cur   strings.Builder
		quote rune
	)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			cur.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
			cur.WriteRune(r)
		case r == ';' || r == '\n':
			flush()
		case (r == '&' || r == '|') && i+1 < len(rs) && rs[i+1] == r:
			flush()
			i++
		case r == '|':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// commandWords returns the words of a command without leading environment
// assignments (NAME=value).
func commandWords(cmd string) []string {
	f := strings.Fields(cmd)
	for len(f) > 0 && strings.Contains(f[0], "=") && !strings.HasPrefix(f[0], "=") {
		f = f[1:]
	}
	return f
}

// CommandPrefix is the approved prefix of one command: its first one to
// three words from the arity table.
func CommandPrefix(cmd string) string {
	w := commandWords(cmd)
	if len(w) == 0 {
		return ""
	}
	n := 1
	if a, ok := shellArity[w[0]]; ok {
		n = a
	}
	if len(w) >= 2 {
		if a, ok := shellArity[w[0]+" "+w[1]]; ok {
			n = a
		}
	}
	if n > len(w) {
		n = len(w)
	}
	return strings.Join(w[:n], " ")
}

// resources are what a check is decided on: each command of a shell line,
// otherwise the single target.
func resources(c Check) []string {
	if c.Command {
		if cmds := SplitCommands(c.Target); len(cmds) > 0 {
			return cmds
		}
	}
	return []string{c.Target}
}

// savePatterns are the patterns an allow-always reply stores for a check:
// Check.Save when the tool set it; the prefix plus " *" of every command for
// shell; the exact target for a path outside the project; "*" otherwise.
func savePatterns(c Check) []string {
	if len(c.Save) > 0 {
		return c.Save
	}
	if c.Command {
		var out []string
		seen := map[string]bool{}
		for _, cmd := range SplitCommands(c.Target) {
			if p := CommandPrefix(cmd); p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p+" *")
			}
		}
		return out
	}
	if c.Outside {
		if c.Target == "" {
			return nil
		}
		return []string{c.Target}
	}
	return []string{"*"}
}

// ruleMatches reports whether a saved pattern approves one resource. A
// pattern "X *" also approves the bare "X".
func ruleMatches(pattern, resource string) bool {
	if Match(pattern, resource) {
		return true
	}
	if base, ok := strings.CutSuffix(pattern, " *"); ok && strings.TrimSpace(resource) == base {
		return true
	}
	return false
}

// savedAllows reports whether rules approve every resource of a check. A
// check outside the project only matches exact saved paths, so "*" saved
// for in-project use never approves outside paths.
func savedAllows(rules []Rule, c Check) bool {
	res := resources(c)
	for _, r := range res {
		ok := false
		for _, rule := range rules {
			if rule.Tool != AnyTool && rule.Tool != c.Tool && (rule.Tool == "" || rule.Tool != legacyNames[c.Tool]) {
				continue
			}
			if c.Outside && !c.Command {
				if rule.Pattern == r {
					ok = true
					break
				}
				continue
			}
			if ruleMatches(rule.Pattern, r) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return len(res) > 0
}
