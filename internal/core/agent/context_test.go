package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestEnvironmentEntry(t *testing.T) {
	e := Environment{Dir: "/w/sub", Root: "/w", Git: true, Platform: "linux"}
	got := e.Entry()
	want := "- Working directory: /w/sub\n- Project root: /w\n- Git repository: yes\n- Platform: linux"
	if got.Key != EntryEnvironment || got.Value != want {
		t.Fatalf("entry = %+v", got)
	}
	// The temp folder line appears only when a folder is set.
	e.Git, e.Temp = false, "/data/tmp"
	v := e.Entry().Value
	if !strings.Contains(v, "Git repository: no") || !strings.HasSuffix(v, "use /data/tmp; it exists and needs no approval.") {
		t.Fatalf("entry with temp = %q", v)
	}
}

func TestDetectEnvironment(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	e := DetectEnvironment(sub, root)
	if e.Git || e.Dir != sub || e.Root != root || e.Platform != runtime.GOOS || e.Temp != "" {
		t.Fatalf("no git: %+v", e)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !DetectEnvironment(sub, root).Git || !DetectEnvironment(sub, sub).Git {
		t.Fatal("git repository not detected")
	}
	if e := DetectEnvironment(root, ""); e.Root != root {
		t.Fatalf("empty root = %+v", e)
	}
}

func TestDateEntryDayGranularity(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	morning := DateEntry(time.Date(2025, 3, 4, 0, 5, 0, 0, loc))
	evening := DateEntry(time.Date(2025, 3, 4, 23, 59, 0, 0, loc))
	if morning != evening || morning.Value != "Tuesday, March 4, 2025" || morning.Key != EntryDate {
		t.Fatalf("date = %+v / %+v", morning, evening)
	}
	if DateEntry(time.Date(2025, 3, 5, 0, 0, 0, 0, loc)) == morning {
		t.Fatal("next day renders the same")
	}
	if got := morning.Render(); got != "Today's date: Tuesday, March 4, 2025" {
		t.Fatalf("render = %q", got)
	}
}

func TestInstructionEntriesOrderAndRender(t *testing.T) {
	files := []InstructionFile{{Path: "/a/AGENTS.md", Content: "A"}, {Path: "/b/AGENTS.md", Content: "B"}}
	env := Environment{Dir: "/a", Root: "/a", Platform: "linux"}
	now := time.Date(2025, 1, 6, 12, 0, 0, 0, time.UTC)
	got := InstructionEntries(files, &env, now)
	var keys []string
	for _, e := range got {
		keys = append(keys, e.Key)
	}
	want := []string{"file:/a/AGENTS.md", "file:/b/AGENTS.md", EntryEnvironment, EntryDate}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v", keys)
	}
	// File entries render as before, so the baseline of files alone is
	// unchanged.
	if RenderEntries(got[:2]) != RenderInstructions(files) ||
		RenderInstructions(files) != "Instructions from: /a/AGENTS.md\nA\n\nInstructions from: /b/AGENTS.md\nB" {
		t.Fatalf("files render = %q", RenderEntries(got[:2]))
	}
	// Without an environment only the date is added.
	if got := InstructionEntries(nil, nil, now); len(got) != 1 || got[0].Key != EntryDate {
		t.Fatalf("no env = %+v", got)
	}
	// The entries form the last system block of a request.
	hist := []session.MessageWithParts{mk("u1", "user", textPart("hi"))}
	req, err := BuildRequest(RequestInput{Agent: Agent{Prompt: "P"}, Instructions: []InstructionFile{{Path: "/x", Content: "X"}}, Entries: got, History: hist})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(req.System, []string{"P", RenderEntries(got)}) {
		t.Fatalf("system = %q", req.System)
	}
	if !strings.Contains(req.System[1], "Where you are running:\n- Working directory: /a") {
		t.Fatalf("baseline = %q", req.System[1])
	}
}

func TestModelFamily(t *testing.T) {
	cases := []struct{ provider, model, want string }{
		{"anthropic", "claude-sonnet-4-5", FamilyAnthropic},
		{"amazon-bedrock", "us.anthropic.claude-3-7-sonnet", FamilyAnthropic},
		{"openrouter", "anthropic/claude-opus-4", FamilyAnthropic},
		{"openai", "gpt-5", FamilyOpenAI},
		{"azure", "o3-mini", FamilyOpenAI},
		{"openrouter", "openai/gpt-4.1", FamilyOpenAI},
		{"google", "gemini-2.5-pro", FamilyGoogle},
		{"vertex", "gemini-2.5-flash", FamilyGoogle},
		{"openai", "custom-model", FamilyOpenAI},
		{"groq", "llama-3.3-70b", ""},
	}
	for _, c := range cases {
		if got := ModelFamily(c.provider, c.model); got != c.want {
			t.Errorf("ModelFamily(%q, %q) = %q, want %q", c.provider, c.model, got, c.want)
		}
	}
}

func TestPromptForVariants(t *testing.T) {
	old := variantFS
	t.Cleanup(func() { variantFS = old })
	variantFS = fstest.MapFS{"prompts/build.anthropic.txt": {Data: []byte("BUILD FOR CLAUDE")}}

	b, err := Resolve(config.Config{}, Build)
	if err != nil {
		t.Fatal(err)
	}
	if got := promptFor(b, "anthropic", "claude-sonnet-4-5"); got != "BUILD FOR CLAUDE\n\n"+familyText("anthropic") {
		t.Fatalf("variant = %q", got)
	}
	// No variant for the family, or no family: the default prompt.
	if got := promptFor(b, "openai", "qwen"); got != b.Prompt {
		t.Fatalf("openai = %q", got)
	}
	if got := promptFor(b, "groq", "llama"); got != b.Prompt {
		t.Fatalf("no family = %q", got)
	}
	// A custom agent without its own prompt uses the build variants.
	cfg := config.Config{Agents: map[string]config.Agent{"mine": {Description: "d"}}}
	m, err := Resolve(cfg, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if got := promptFor(m, "anthropic", "claude-x"); got != "BUILD FOR CLAUDE\n\n"+familyText("anthropic") {
		t.Fatalf("custom agent = %q", got)
	}
	// A prompt set in the config wins over the variant.
	cfg = config.Config{Agents: map[string]config.Agent{Build: {Prompt: "MINE"}}}
	b, _ = Resolve(cfg, Build)
	if got := promptFor(b, "anthropic", "claude-sonnet-4-5"); got != "MINE" {
		t.Fatalf("config prompt = %q", got)
	}
}

// The embedded prompts load: every built-in agent has its default file.
func TestEmbeddedPrompts(t *testing.T) {
	for _, n := range []string{Build, Plan, General, Explore} {
		a, err := Resolve(config.Config{}, n)
		if err != nil {
			t.Fatal(err)
		}
		if a.PromptFile != n || a.Prompt == "" || promptFor(a, "fake", "m") != a.Prompt {
			t.Fatalf("%s: file %q, prompt %d bytes", n, a.PromptFile, len(a.Prompt))
		}
	}
}

func TestToolGuidanceOnlyOfferedTools(t *testing.T) {
	if got := toolGuidance(nil); got != "" {
		t.Fatalf("no tools = %q", got)
	}
	if got := toolGuidance([]provider.ToolSpec{{Name: "mcp_x"}}); got != "" {
		t.Fatalf("mcp only = %q", got)
	}
	got := toolGuidance([]provider.ToolSpec{{Name: "read"}, {Name: "mcp_x"}, {Name: "shell"}})
	lines := strings.Split(got, "\n")
	if len(lines) != 3 || lines[0] != "Tool notes:" || !strings.HasPrefix(lines[1], "- read:") || !strings.HasPrefix(lines[2], "- shell:") {
		t.Fatalf("guidance = %q", got)
	}
	// Every built-in tool has a note, and no note names a tool that is not
	// built in.
	for _, n := range DefaultTools {
		if guidance[n] == "" {
			t.Errorf("no note for %s", n)
		}
	}
	if len(guidance) != len(DefaultTools) {
		t.Errorf("notes = %d, built-in tools = %d", len(guidance), len(DefaultTools))
	}
	// The block sits between the agent prompt and the baseline.
	hist := []session.MessageWithParts{mk("u1", "user", textPart("hi"))}
	req, err := BuildRequest(RequestInput{Agent: Agent{Prompt: "P"}, Instructions: []InstructionFile{{Path: "/a", Content: "A"}}, History: hist, Tools: []provider.ToolSpec{{Name: "grep"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.System) != 3 || req.System[1] != "Tool notes:\n- "+guidance["grep"] {
		t.Fatalf("system = %q", req.System)
	}
}

func TestObserveDeltas(t *testing.T) {
	stored := []InstructionEntry{
		{Key: "file:/w/AGENTS.md", Value: "a"}, {Key: "file:/w/old.md", Value: "o"},
		{Key: EntryEnvironment, Value: "env"}, {Key: EntryDate, Value: "Tuesday"},
	}
	var vals []session.InstructionValue
	for _, e := range stored {
		vals = append(vals, session.InstructionValue{Key: e.Key, Value: e.Value})
	}
	st := session.InstructionState{Current: session.HashInstructions(vals)}
	if got := Observe(stored, st); got != nil {
		t.Fatalf("no change: %v", got)
	}
	now := []InstructionEntry{
		{Key: "file:/w/new.md", Value: "n"}, {Key: "file:/w/AGENTS.md", Value: "a"},
		{Key: EntryEnvironment, Value: "env"}, {Key: EntryDate, Value: "Wednesday"},
	}
	want := []InstructionDelta{
		{Key: "file:/w/new.md", Value: "n"}, {Key: EntryDate, Value: "Wednesday"},
		{Key: "file:/w/old.md", Removed: true},
	}
	if got := Observe(now, st); !reflect.DeepEqual(got, want) {
		t.Fatalf("deltas = %+v, want %+v", got, want)
	}
}

func TestUpdateTextCarriesContentAndRemovals(t *testing.T) {
	got := updateText([]InstructionDelta{
		{Key: "file:/w/AGENTS.md", Value: "use tabs"}, {Key: EntryDate, Value: "Wednesday, March 5, 2025"},
		{Key: "file:/w/old.md", Removed: true}, {Key: EntryEnvironment, Removed: true},
	})
	for _, s := range []string{
		"Instructions from: /w/AGENTS.md\nuse tabs",
		"Today's date: Wednesday, March 5, 2025",
		"/w/old.md are gone",
		"where you are running are no longer available",
	} {
		if !strings.Contains(got, s) {
			t.Errorf("update text lacks %q:\n%s", s, got)
		}
	}
}

// The build prompt does not tell the model to narrate, and the shell note
// about chained separators is sent only when the shell tool is offered.
func TestBuildPromptNoNarrateShellNote(t *testing.T) {
	b, err := promptFS.ReadFile("prompts/build.txt")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Narrate as you work") {
		t.Error("build.txt still has the narrate line")
	}
	with := toolGuidance([]provider.ToolSpec{{Name: "shell"}})
	if !strings.Contains(with, `echo "===="`) || !strings.Contains(with, "printf '---'") {
		t.Errorf("shell note missing: %q", with)
	}
	if got := toolGuidance([]provider.ToolSpec{{Name: "read"}}); strings.Contains(got, "printf") {
		t.Errorf("note without shell: %q", got)
	}
}
