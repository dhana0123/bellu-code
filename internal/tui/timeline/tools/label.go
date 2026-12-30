package tools

import (
	"fmt"
	"strings"
	"unicode"
)

// Canonical maps tool aliases to their canonical names, as the web formatter
// does.
func Canonical(name string) string {
	switch name {
	case "bash":
		return "shell"
	case "task":
		return "subagent"
	case "apply_patch":
		return "patch"
	}
	return name
}

// DisplayName is the name the web formatter uses for display. The todo tool is
// shown as todowrite.
func DisplayName(tool string) string {
	if tool == "todo" {
		return "todowrite"
	}
	return Canonical(tool)
}

var displayed = map[string]bool{
	"shell": true, "glob": true, "read": true, "grep": true, "webfetch": true, "websearch": true,
	"write": true, "edit": true, "subagent": true, "patch": true, "todowrite": true,
	"question": true, "skill": true,
}

// Display is the label family of a tool: its canonical name when the web
// formatter has a dedicated label, else "generic".
func Display(tool string) string {
	n := DisplayName(tool)
	if displayed[n] {
		return n
	}
	return "generic"
}

// Label is an inline row label: icon, text, and the running label shown
// while the tool is pending or running.
type Label struct {
	Icon    string
	Text    string
	Running string
}

func pathOf(in Rec) string {
	if p := str(in["filePath"]); p != "" {
		return p
	}
	return str(in["path"])
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func matchSuffix(in Rec, meta Rec, key string) string {
	out := ""
	if p := str(in["path"]); p != "" {
		out = " in " + p
	}
	if n, ok := num(meta[key]); ok {
		c := int(n)
		out += fmt.Sprintf(" (%d %s)", c, plural(c, "match", "matches"))
	}
	return out
}

func titlecase(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// LabelFor ports inlineToolLabel of the web formatter.
func LabelFor(v ToolView) Label {
	name := DisplayName(v.Tool)
	in, meta := v.Input, v.Metadata
	switch Display(v.Tool) {
	case "read":
		label := "Read " + pathOf(in)
		off, hasOff := num(in["offset"])
		lim, hasLim := num(in["limit"])
		if hasOff || hasLim {
			start := int(off)
			if start == 0 {
				start = 1
			}
			end := ""
			if lim != 0 {
				end = fmt.Sprint(start + int(lim) - 1)
			}
			label += fmt.Sprintf(":%d-%s", start, end)
		}
		return Label{"→", label, "Reading file…"}
	case "glob":
		return Label{"✱", fmt.Sprintf("Glob %s%s", quote(str(in["pattern"])), matchSuffix(in, meta, "count")), "Finding files…"}
	case "grep":
		return Label{"✱", fmt.Sprintf("Grep %s%s", quote(str(in["pattern"])), matchSuffix(in, meta, "matches")), "Searching content…"}
	case "webfetch":
		return Label{"%", "WebFetch " + str(in["url"]), "Fetching from the web…"}
	case "websearch":
		q := str(in["query"])
		if p := titlecase(str(meta["provider"])); p != "" {
			return Label{"◈", fmt.Sprintf("Web Search via %s %s", p, quote(q)), "Searching web…"}
		}
		return Label{"◈", fmt.Sprintf("Web Search %s", quote(q)), "Searching web…"}
	case "write":
		return Label{"←", "Write " + pathOf(in), "Preparing write…"}
	case "todowrite":
		if v.Status == "error" {
			return Label{"⚙", "Todo update failed", "Updating todos…"}
		}
		return Label{"⚙", "Cleared todos", "Updating todos…"}
	case "question":
		n := 0
		if qs, ok := in["questions"].([]any); ok {
			n = len(qs)
		}
		return Label{"→", fmt.Sprintf("Asked %d %s", n, plural(n, "question", "questions")), "Asking questions…"}
	case "skill":
		n := firstNonEmpty(str(meta["name"]), str(in["id"]), str(in["name"]))
		return Label{"→", "Skill " + quote(n), "Loading skill…"}
	case "subagent":
		continuation := str(in["sessionID"]) != ""
		agent := titlecase(firstNonEmpty(str(in["agent"]), str(in["subagent_type"]), "General"))
		desc := firstNonEmpty(str(in["description"]), "Subagent")
		label := agent + " Subagent — " + desc
		if continuation {
			label = "Continue subagent — " + desc
		}
		if m := firstNonEmpty(str(meta["model"]), str(in["model"])); m != "" {
			label += " · " + m
		}
		if c, ok := num(meta["cost"]); ok && c > 0 {
			label += fmt.Sprintf(" · $%.2f", c)
		}
		icon := "│"
		if continuation && v.Status != "running" {
			icon = "↳"
		} else if v.Status == "completed" {
			icon = "✓"
		}
		return Label{icon, label, "Delegating…"}
	}
	text := name
	if s := strings.Join(strings.Fields(orderedSummary(v)), " "); s != "" {
		text += " " + s
	}
	icon := "✓"
	if v.Status == "error" && Display(v.Tool) == "generic" {
		icon = "✗"
	}
	return Label{icon, text, name}
}

// IsPending reports whether the web inline row still shows the running label
// for the tool: its main argument is not known yet and it has not failed.
func IsPending(v ToolView) bool {
	if v.Status == "error" {
		return false
	}
	in, meta := v.Input, v.Metadata
	switch Display(v.Tool) {
	case "read", "write":
		return !(pathOf(in) != "" && (v.Tool != "write" || v.Status == "completed"))
	case "glob", "grep":
		return str(in["pattern"]) == ""
	case "webfetch":
		return str(in["url"]) == ""
	case "websearch":
		return str(in["query"]) == ""
	case "subagent":
		return str(in["description"]) == ""
	case "skill":
		return firstNonEmpty(str(meta["name"]), str(in["id"]), str(in["name"])) == ""
	case "question":
		qs, _ := in["questions"].([]any)
		return len(qs) == 0
	}
	return v.Status != "completed"
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// RunningLabel is the label shown while the tool is pending or running.
func RunningLabel(v ToolView) string { return LabelFor(v).Running }

// TodoMarker is the marker of a todo status, as the Web_App shows it:
// `[✓]` completed, `[•]` in progress, `[-]` cancelled and `[ ]` pending
// (Requirement 21.87).
func TodoMarker(status string) string {
	switch status {
	case "completed":
		return "[✓]"
	case "in_progress":
		return "[•]"
	case "cancelled":
		return "[-]"
	}
	return "[ ]"
}

var exploreName = map[string]string{"glob": "search", "grep": "search", "websearch": "search", "seek": "search", "webfetch": "fetch"}
var explorePlural = map[string]string{"search": "searches", "fetch": "fetches"}

// ExplorationLabel is "Explored: 2 reads, 1 search", or "Exploring: ..." while
// any tool is pending or running. Counts keep first-appearance order.
func ExplorationLabel(views []ToolView) string {
	var order []string
	counts := map[string]int{}
	active := false
	for _, v := range views {
		n := v.Tool
		if g, ok := exploreName[n]; ok {
			n = g
		}
		if counts[n] == 0 {
			order = append(order, n)
		}
		counts[n]++
		if IsActive(v.Status) {
			active = true
		}
	}
	parts := make([]string, len(order))
	for i, n := range order {
		word := n + "s"
		if p, ok := explorePlural[n]; ok {
			word = p
		}
		if counts[n] == 1 {
			word = n
		}
		parts[i] = fmt.Sprintf("%d %s", counts[n], word)
	}
	head := "Explored"
	if active {
		head = "Exploring"
	}
	return head + ": " + strings.Join(parts, ", ")
}

// IsActive reports whether a status is pending or running.
func IsActive(status string) bool { return status == "pending" || status == "running" }

func quote(s string) string { return "\"" + s + "\"" }
