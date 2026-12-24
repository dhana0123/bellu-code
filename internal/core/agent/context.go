package agent

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// This file holds the context the model gets besides the conversation: the
// instruction entries (instruction files, the environment, the date), the
// prompt variants by model family and the tool guidance block.

// Instruction entry keys. A file entry's key is EntryFilePrefix followed by
// the absolute path of the file.
const (
	EntryFilePrefix  = "file:"
	EntryEnvironment = "environment"
	EntryDate        = "date"
)

// InstructionEntry is one named piece of the session's instructions. Key
// identifies the entry across steps; Value is its current content. The
// Instruction_Baseline is the rendering of the entries of a session's first
// step; a later step compares keys and value hashes to find changed,
// added and removed entries.
type InstructionEntry struct {
	Key   string
	Value string
}

// Render returns the entry as it appears in the Instruction_Baseline.
func (e InstructionEntry) Render() string {
	switch {
	case strings.HasPrefix(e.Key, EntryFilePrefix):
		return "Instructions from: " + strings.TrimPrefix(e.Key, EntryFilePrefix) + "\n" + e.Value
	case e.Key == EntryEnvironment:
		return "Where you are running:\n" + e.Value
	case e.Key == EntryDate:
		return "Today's date: " + e.Value
	}
	return e.Value
}

// RenderEntries renders entries as one system block, in the given order.
// No entries render as "".
func RenderEntries(entries []InstructionEntry) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, e.Render())
	}
	return strings.Join(parts, "\n\n")
}

// FileEntries turns instruction files into entries, keeping their order.
func FileEntries(files []InstructionFile) []InstructionEntry {
	out := make([]InstructionEntry, 0, len(files))
	for _, f := range files {
		out = append(out, InstructionEntry{Key: EntryFilePrefix + f.Path, Value: f.Content})
	}
	return out
}

// InstructionEntries returns all entries of a step in render order: the
// instruction files, then the environment (when env is not nil), then the
// date of now. The date comes last because it is the entry that changes
// most often.
func InstructionEntries(files []InstructionFile, env *Environment, now time.Time) []InstructionEntry {
	out := FileEntries(files)
	if env != nil {
		out = append(out, env.Entry())
	}
	return append(out, DateEntry(now))
}

// DateEntry is the date entry for t, with day granularity in t's location,
// e.g. "Tuesday, March 4, 2025".
func DateEntry(t time.Time) InstructionEntry {
	return InstructionEntry{Key: EntryDate, Value: t.Format("Monday, January 2, 2006")}
}

// InstructionDelta is one entry that differs from the stored current
// state: added or changed (Value holds the new content) or Removed.
type InstructionDelta struct {
	Key     string
	Value   string
	Removed bool
}

// Observe compares the entries of a step with the current state st.Current
// and returns the added and changed entries in entry order, then the
// removed keys in their stored order. No difference returns nil.
func Observe(entries []InstructionEntry, st session.InstructionState) []InstructionDelta {
	known := make(map[string]string, len(st.Current))
	for _, h := range st.Current {
		known[h.Key] = h.Hash
	}
	seen := make(map[string]bool, len(entries))
	var out []InstructionDelta
	for _, e := range entries {
		seen[e.Key] = true
		if h, ok := known[e.Key]; !ok || h != session.HashInstruction(e.Value) {
			out = append(out, InstructionDelta{Key: e.Key, Value: e.Value})
		}
	}
	for _, h := range st.Current {
		if !seen[h.Key] {
			out = append(out, InstructionDelta{Key: h.Key, Removed: true})
		}
	}
	return out
}

// updateText is the synthetic message that tells the model about deltas.
func updateText(deltas []InstructionDelta) string {
	parts := []string{"Your instructions have changed. What follows replaces what you were told earlier for these entries; everything else still applies."}
	for _, d := range deltas {
		if d.Removed {
			parts = append(parts, removalNote(d.Key))
			continue
		}
		parts = append(parts, InstructionEntry{Key: d.Key, Value: d.Value}.Render())
	}
	return strings.Join(parts, "\n\n")
}

func removalNote(key string) string {
	switch {
	case strings.HasPrefix(key, EntryFilePrefix):
		return "Removed: the instructions from " + strings.TrimPrefix(key, EntryFilePrefix) + " are gone; stop following them."
	case key == EntryEnvironment:
		return "Removed: the details of where you are running are no longer available."
	case key == EntryDate:
		return "Removed: today's date is no longer given."
	}
	return "Removed: the instruction entry " + key + " no longer applies."
}

func toValues(entries []InstructionEntry) []session.InstructionValue {
	out := make([]session.InstructionValue, 0, len(entries))
	for _, e := range entries {
		out = append(out, session.InstructionValue{Key: e.Key, Value: e.Value})
	}
	return out
}

// syncInstructions runs before each step's request. The first step of a
// session stores entries as the baseline; a later step whose entries differ
// from the current state stores one update message before the request. It
// returns the rendered baseline, which every request of the session starts
// with.
func (t *turn) syncInstructions(entries []InstructionEntry) (string, error) {
	d := t.r.d
	ctx := context.Background()
	st, ok, err := d.Store.GetInstructionState(ctx, d.SessionID)
	if err != nil {
		return "", err
	}
	if !ok {
		if err := d.Store.StartInstructions(ctx, d.SessionID, toValues(entries)); err != nil {
			return "", err
		}
	} else if deltas := Observe(entries, st); len(deltas) > 0 {
		if err := d.Store.AddInstructionUpdate(ctx, session.InstructionUpdate{
			MessageID: session.NewMessageID(), SessionID: d.SessionID, TurnID: t.id, Agent: t.in.Agent.Name,
			Text: updateText(deltas), Current: toValues(entries),
		}); err != nil {
			return "", err
		}
	}
	base, err := d.Store.InstructionBaseline(ctx, d.SessionID)
	if err != nil {
		return "", err
	}
	out := make([]InstructionEntry, 0, len(base))
	for _, v := range base {
		out = append(out, InstructionEntry{Key: v.Key, Value: v.Value})
	}
	return RenderEntries(out), nil
}

// Environment describes where the session runs.
type Environment struct {
	Dir      string // working directory of the session
	Root     string // project (workspace) root
	Git      bool   // the project is a git repository
	Platform string // runtime.GOOS
	Temp     string // preferred temp folder; the line is left out when empty
}

// DetectEnvironment describes a session working in dir inside the project
// at root. Git is set when root or one of its parents holds a .git entry.
// The New_Project has no pre-approved temp folder, so Temp stays empty.
func DetectEnvironment(dir, root string) Environment {
	if root == "" {
		root = dir
	}
	if dir == "" {
		dir = root
	}
	return Environment{Dir: dir, Root: root, Git: inGitRepo(root), Platform: runtime.GOOS}
}

func inGitRepo(root string) bool {
	if root == "" {
		return false
	}
	for dir := clean(root); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

// Entry returns the environment as an instruction entry.
func (e Environment) Entry() InstructionEntry {
	git := "no"
	if e.Git {
		git = "yes"
	}
	lines := []string{
		"- Working directory: " + e.Dir,
		"- Project root: " + e.Root,
		"- Git repository: " + git,
		"- Platform: " + e.Platform,
	}
	if e.Temp != "" {
		lines = append(lines, "- Temporary files: use "+e.Temp+"; it exists and needs no approval.")
	}
	return InstructionEntry{Key: EntryEnvironment, Value: strings.Join(lines, "\n")}
}

// Model families with their own prompt variants.
const (
	FamilyAnthropic = "anthropic"
	FamilyOpenAI    = "openai"
	FamilyGoogle    = "google"
)

// ModelFamily returns the family of a model from its provider id and model
// id, or "" when it has none. The model id decides first, so that a gateway
// or cloud provider serving another vendor's model gets that vendor's
// family; the provider id decides for model ids without a known prefix.
func ModelFamily(providerID, modelID string) string {
	m := strings.ToLower(modelID)
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	// Bedrock ids look like "us.anthropic.claude-...".
	if i := strings.LastIndex(m, "anthropic."); i >= 0 {
		m = m[i+len("anthropic."):]
	}
	switch {
	case strings.HasPrefix(m, "claude"):
		return FamilyAnthropic
	case strings.HasPrefix(m, "gpt-"), strings.HasPrefix(m, "codex"),
		strings.HasPrefix(m, "o1"), strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return FamilyOpenAI
	case strings.HasPrefix(m, "gemini"):
		return FamilyGoogle
	}
	switch providerID {
	case "anthropic":
		return FamilyAnthropic
	case "openai":
		return FamilyOpenAI
	case "google", "vertex":
		return FamilyGoogle
	}
	return ""
}

// variantFS holds the prompt variants; tests replace it.
var variantFS fs.FS = promptFS

// promptFor returns the system prompt of a for the model: a prompt set in
// the config as is, else the embedded prompts/<name>.<family>.txt when it
// exists (else the agent's default prompt), with the Family_Prompts of the
// model applied (see ApplyFamilyPrompts).
func promptFor(a Agent, providerID, modelID string) string {
	return promptForModel(a, providerID, modelID, "", "")
}

// promptForModel is promptFor with the catalog name and family of the model
// where the caller has them; the kimi rule uses them.
func promptForModel(a Agent, providerID, modelID, name, family string) string {
	if a.PromptFile == "" {
		return a.Prompt
	}
	base := a.Prompt
	if f := ModelFamily(providerID, modelID); f != "" {
		if b, err := fs.ReadFile(variantFS, "prompts/"+a.PromptFile+"."+f+".txt"); err == nil {
			base = string(b)
		}
	}
	return ApplyFamilyPrompts(base, ModelMatch{ID: modelID, Name: name, Family: family})
}

// guidance holds one usage note per built-in tool. Only notes of offered
// tools are sent.
var guidance = map[string]string{
	"read":      "read: read a file before you edit it; for large files read the part you need with an offset and a limit.",
	"list":      "list: shows a folder's entries; use glob or grep to search instead of listing folder after folder.",
	"glob":      "glob: finds files by name pattern, such as **/*_test.go.",
	"grep":      "grep: searches file contents with a regular expression; narrow it with a path or a file pattern.",
	"write":     "write: creates a file or replaces all of it; for an existing file read it first and prefer edit for small changes.",
	"edit":      "edit: replaces an exact piece of text; include enough surrounding lines so that it matches once.",
	"patch":     "patch: applies changes to several places or files in one call.",
	"shell":     "shell: runs builds, tests, git and other commands; do not use it to read, search or edit files when a tool for that is on offer. Do not chain commands with separators like `echo \"====\";` or `printf '---'`; the extra output is noise for the user.",
	"webfetch":  "webfetch: reads a web page from a URL you know.",
	"seek":      "seek: looks up known CVEs and their fixes for weaknesses (CWE ids) a change may have; for security-sensitive code, prefer handing the task to the seek subagent.",
	"findings":  "findings: the project's security findings. list and get read them; update sets in_progress, open, ignored, accepted_risk or completed (after you fix it) with a reason (never resolved: a rescan resolves a fixed finding); rescan scans the project again. Agents without update and rescan only read.",
	"sbom":      "sbom: the project's packages, licenses and ecosystems; search a package to see its known vulnerabilities and fixed versions. Check it before you add or change a dependency.",
	"graph":     "graph: read-only queries on the knowledge graph (describe_schema, find_entities, get_entity, get_neighbors, find_path, impact_of, reachable_vulns, blast_radius); use it to see what a change reaches.",
	"websearch": "websearch: searches the web for current information; cite the pages you use.",
	"todo":      "todo: keeps the step list of multi-step work; update it as steps start and finish.",
	"question":  "question: asks the user when an answer changes the work and the project cannot tell you; offer choices when you can.",
	"skill":     "skill: loads a skill's instructions when its description fits the task.",
	"subagent":  "subagent: hands a self-contained task to another agent; start several in one response when the tasks are independent.",
	"worktree":  "worktree: moves this session into a git worktree on its own branch, or back; only when the user wants isolated work.",
	"schedule":  "schedule: sends this session a prompt later or on a repeat; use it when the user asks to check back or poll.",
	"artifact":  "artifact: makes a page, chart or report the user views in the artifact panel; not for project files.",
	"codemode":  "codemode: runs a short JavaScript program that calls the tools it lists; use it to chain or filter many calls in one step.",
}

// toolGuidance returns the system block with usage notes for the offered
// tools, or "" when none of them has a note. Notes follow the order of
// tools; it depends only on the tool list.
func toolGuidance(tools []provider.ToolSpec) string {
	var lines []string
	for _, t := range tools {
		if g, ok := guidance[t.Name]; ok {
			lines = append(lines, "- "+g)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Tool notes:\n" + strings.Join(lines, "\n")
}
