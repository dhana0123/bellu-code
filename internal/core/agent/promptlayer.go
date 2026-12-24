package agent

import (
	"embed"
	"regexp"
	"strconv"
	"strings"
)

// This file is the Prompt_Layer: per-model-family prompts ported from
// OpenCode's core/src/plugin/optimize.ts. A matching rule's Family_Prompt is
// combined onto the agent prompt by its mode. As in OpenCode, every rule is
// tried in order and each match combines onto the result of the rules before
// it; this is not first-match-only. Rules cannot overlap in practice (their
// id conditions differ), except that a model id may hold both "gpt" and
// "claude" or "trinity"; then both apply, in order.

//go:embed prompts/family/*.txt
var familyFS embed.FS

// PromptMode says how a Family_Prompt combines with the agent prompt.
type PromptMode int

const (
	// ModeOverride replaces the agent prompt.
	ModeOverride PromptMode = iota
	// ModeAppend adds the Family_Prompt after the agent prompt.
	ModeAppend
	// ModeAfterFirstLine inserts the Family_Prompt after the first line.
	ModeAfterFirstLine
)

// ModelMatch is what the rules look at. Name and Family are optional and
// come from the catalog.
type ModelMatch struct{ ID, Name, Family string }

// FamilyPrompt is one selected Family_Prompt.
type FamilyPrompt struct {
	Name string // file name without .txt, e.g. "gpt-6.2"
	Text string
	Mode PromptMode
}

// toolGuidancePlaceholder is OpenCode's template slot for tool notes
// (SessionSystemPrompt.render). Bellu sends its tool notes as a separate
// system block (toolGuidance), so renderFamily drops the slot, with its
// line, instead of rendering it a second time.
const toolGuidancePlaceholder = "${OPENCODE_TOOL_GUIDANCE}"

var gpt62Ids = []string{"gpt-6.2", "gpt-6-2", "gpt-62", "gpt-latest", "gpt-sol-latest", "gpt-terra-latest"}

var astraVersion = regexp.MustCompile(`gpt-(\d)(?:[.-]?(\d+))?-astra\b`)

func familyText(name string) string {
	b, err := familyFS.ReadFile("prompts/family/" + name + ".txt")
	if err != nil {
		panic(err) // embedded at build time
	}
	return renderFamily(string(b))
}

// renderFamily drops the tool guidance slot and its line.
func renderFamily(s string) string {
	s = strings.ReplaceAll(s, toolGuidancePlaceholder+"\n", "")
	return strings.ReplaceAll(s, toolGuidancePlaceholder, "")
}

func openAIName(id string) string {
	if strings.Contains(id, "gpt-astra-latest") {
		return "gpt-astra-6.3"
	}
	for _, p := range gpt62Ids {
		if strings.Contains(id, p) {
			return "gpt-6.2"
		}
	}
	if !strings.Contains(id, "gpt") {
		return ""
	}
	if !strings.Contains(id, "astra") {
		return "gpt"
	}
	m := astraVersion.FindStringSubmatch(id)
	if m == nil {
		return "gpt-astra"
	}
	major, _ := strconv.Atoi(m[1])
	minor := 0
	if m[2] != "" {
		minor, _ = strconv.Atoi(m[2])
	}
	if major > 6 || (major == 6 && minor >= 3) {
		return "gpt-astra-6.3"
	}
	return "gpt-astra"
}

func kimiMatches(m ModelMatch) bool {
	// A catalogued model is decided by its family alone; id and name only
	// cover models without one.
	if f := strings.ToLower(m.Family); f != "" {
		return strings.HasPrefix(f, "kimi")
	}
	return strings.Contains(strings.ToLower(m.ID+" "+m.Name), "kimi")
}

// SelectFamilyPrompts returns the matching Family_Prompts in rule order:
// OpenAI, Anthropic, Arcee, Meta (ember, then muse), Kimi.
func SelectFamilyPrompts(m ModelMatch) []FamilyPrompt {
	id := strings.ToLower(m.ID)
	var out []FamilyPrompt
	add := func(name string, mode PromptMode) {
		out = append(out, FamilyPrompt{Name: name, Text: familyText(name), Mode: mode})
	}
	if n := openAIName(id); n != "" {
		add(n, ModeOverride)
	}
	if strings.Contains(id, "claude") {
		add("anthropic", ModeAppend)
	}
	if strings.Contains(id, "trinity") {
		add("trinity", ModeOverride)
	}
	if strings.Contains(id, "muse-ember") {
		add("meta-ember", ModeAfterFirstLine)
	}
	if strings.Contains(id, "muse") {
		add("meta", ModeAppend)
	}
	if kimiMatches(m) {
		add("kimi", ModeAppend)
	}
	return out
}

// SelectFamilyPrompt returns the first matching Family_Prompt, or ok false
// when no rule matches. ApplyFamilyPrompts applies all matches.
func SelectFamilyPrompt(m ModelMatch) (text string, mode PromptMode, ok bool) {
	if l := SelectFamilyPrompts(m); len(l) > 0 {
		return l[0].Text, l[0].Mode, true
	}
	return "", ModeOverride, false
}

// ApplyPrompt combines a Family_Prompt onto base by mode.
func ApplyPrompt(base, family string, mode PromptMode) string {
	switch mode {
	case ModeOverride:
		return family
	case ModeAppend:
		return base + "\n\n" + family
	}
	i := strings.Index(base, "\n")
	if i < 0 {
		return base + "\n\n" + family
	}
	head, tail := base[:i], strings.TrimLeft(base[i+1:], "\n")
	if tail == "" {
		return head + "\n\n" + family
	}
	return head + "\n\n" + strings.TrimRight(family, " \t\r\n") + "\n\n" + tail
}

// ApplyFamilyPrompts applies every matching rule in order. When a rule
// overrides, the Secure Build section of the agent prompt, if it has one, is
// added again after the Family_Prompt.
func ApplyFamilyPrompts(base string, m ModelMatch) string {
	text := base
	for _, f := range SelectFamilyPrompts(m) {
		before := text
		text = ApplyPrompt(text, f.Text, f.Mode)
		if f.Mode == ModeOverride {
			if sec := secureSection(before); sec != "" && !strings.Contains(text, sec) {
				text += "\n\n" + sec
			}
		}
	}
	return text
}

// secureSection returns the Secure Build section of a prompt: the lines
// from the "Security" heading to the next heading (a line with no leading
// space or dash that follows) or the end. "" when the prompt has none.
func secureSection(p string) string {
	const head = "\nSecurity\nYou are Secure Build"
	i := strings.Index(p, head)
	if i < 0 {
		return ""
	}
	rest := p[i+1:]
	end := len(rest)
	lines := strings.SplitAfter(rest, "\n")
	pos := 0
	for n, l := range lines {
		if n > 1 && l != "\n" && !strings.HasPrefix(l, "-") && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") &&
			!(len(l) > 1 && l[0] >= '0' && l[0] <= '9') {
			end = pos
			break
		}
		pos += len(l)
	}
	return strings.TrimRight(rest[:end], "\n")
}
