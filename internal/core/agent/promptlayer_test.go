package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// Each embedded Family_Prompt is the OpenCode file with only the tool
// guidance slot dropped.
func TestFamilyPromptFiles(t *testing.T) {
	const ref = "/home/ubuntu/opencode-ref/packages/core/src/plugin/system-prompt/"
	for _, n := range []string{"anthropic", "gpt", "gpt-6.2", "gpt-astra", "gpt-astra-6.3", "kimi", "meta", "meta-ember", "trinity"} {
		b, err := familyFS.ReadFile("prompts/family/" + n + ".txt")
		if err != nil || len(b) == 0 {
			t.Fatalf("%s: %v", n, err)
		}
		got := familyText(n)
		if strings.Contains(got, "OPENCODE_TOOL_GUIDANCE") {
			t.Errorf("%s: slot not dropped", n)
		}
		if want, err := os.ReadFile(ref + n + ".txt"); err == nil && string(want) != string(b) {
			t.Errorf("%s differs from the OpenCode file", n)
		}
	}
	if got := renderFamily("a\n${OPENCODE_TOOL_GUIDANCE}\n\nb"); got != "a\n\nb" {
		t.Fatalf("render = %q", got)
	}
}

func TestSelectFamilyPrompt(t *testing.T) {
	cases := []struct {
		m    ModelMatch
		name string
		mode PromptMode
	}{
		{ModelMatch{ID: "gpt-astra-latest"}, "gpt-astra-6.3", ModeOverride},
		{ModelMatch{ID: "GPT-6.2-sol"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-6-2"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-62"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-latest"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-sol-latest"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-terra-latest"}, "gpt-6.2", ModeOverride},
		{ModelMatch{ID: "gpt-6.3-astra"}, "gpt-astra-6.3", ModeOverride},
		{ModelMatch{ID: "gpt-7-astra"}, "gpt-astra-6.3", ModeOverride},
		{ModelMatch{ID: "gpt-6-astra"}, "gpt-astra", ModeOverride},
		{ModelMatch{ID: "gpt-5-astra"}, "gpt-astra", ModeOverride},
		{ModelMatch{ID: "gpt-astra-x"}, "gpt-astra", ModeOverride},
		{ModelMatch{ID: "gpt-5"}, "gpt", ModeOverride},
		{ModelMatch{ID: "claude-sonnet-4-5"}, "anthropic", ModeAppend},
		{ModelMatch{ID: "Trinity-Large"}, "trinity", ModeOverride},
		{ModelMatch{ID: "muse-ember-1"}, "meta-ember", ModeAfterFirstLine},
		{ModelMatch{ID: "muse-spark"}, "meta", ModeAppend},
		{ModelMatch{ID: "k3", Family: "kimi-code"}, "kimi", ModeAppend},
		{ModelMatch{ID: "x", Name: "Kimi K2"}, "kimi", ModeAppend},
	}
	for _, c := range cases {
		l := SelectFamilyPrompts(c.m)
		if len(l) == 0 || l[0].Name != c.name || l[0].Mode != c.mode || l[0].Text != familyText(c.name) {
			t.Errorf("%+v = %+v, want %s", c.m, l, c.name)
		}
	}
	for _, m := range []ModelMatch{
		{ID: "llama"}, {ID: "kimiko", Family: "other"}, {ID: "k3"}, {ID: "kimi-x", Family: "gemini"},
	} {
		if _, _, ok := SelectFamilyPrompt(m); ok {
			t.Errorf("%+v matched", m)
		}
	}
	// muse-ember matches both Meta rules; both combine, ember first.
	if l := SelectFamilyPrompts(ModelMatch{ID: "muse-ember"}); len(l) != 2 || l[1].Name != "meta" {
		t.Errorf("muse-ember = %+v", l)
	}
}

func TestApplyPromptModes(t *testing.T) {
	if got := ApplyPrompt("base", "fam", ModeOverride); got != "fam" {
		t.Error(got)
	}
	if got := ApplyPrompt("base", "fam", ModeAppend); got != "base\n\nfam" {
		t.Error(got)
	}
	if got := ApplyPrompt("one\n\n\ntwo", "fam\n", ModeAfterFirstLine); got != "one\n\nfam\n\ntwo" {
		t.Errorf("%q", got)
	}
	if got := ApplyPrompt("one", "fam", ModeAfterFirstLine); got != "one\n\nfam" {
		t.Error(got)
	}
	if got := ApplyPrompt("one\n\n", "fam", ModeAfterFirstLine); got != "one\n\nfam" {
		t.Error(got)
	}
}

func TestPromptForFamilies(t *testing.T) {
	b, err := Resolve(config.Config{}, Build)
	if err != nil {
		t.Fatal(err)
	}
	if got := promptForModel(b, "anthropic", "claude-x", "", ""); !strings.HasPrefix(got, b.Prompt) || !strings.HasSuffix(got, familyText("anthropic")) {
		t.Error("anthropic should append")
	}
	got := promptForModel(b, "openai", "gpt-5", "", "")
	if !strings.HasPrefix(got, familyText("gpt")) || !strings.Contains(got, "You are Secure Build") {
		t.Error("gpt should override and keep Secure Build")
	}
	if strings.Contains(got, "Communication\n- Answer in plain") {
		t.Error("Secure Build section should end before Communication")
	}
	if got := promptForModel(b, "groq", "llama", "", ""); got != b.Prompt {
		t.Error("no rule: default prompt")
	}
	if got := promptForModel(b, "x", "k3", "", "kimi"); !strings.HasSuffix(got, familyText("kimi")) {
		t.Error("kimi by catalog family")
	}
	// A config prompt is sent unchanged.
	c, _ := Resolve(config.Config{Agents: map[string]config.Agent{Build: {Prompt: "MINE"}}}, Build)
	if got := promptForModel(c, "openai", "gpt-5", "", ""); got != "MINE" {
		t.Errorf("config prompt = %q", got)
	}
}
