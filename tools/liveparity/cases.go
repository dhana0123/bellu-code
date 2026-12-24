package main

import (
	"fmt"
	"os"
	"strings"
)

// Case is one Parity_Check_Case: the same prompt and model sent through the
// oracle and through bellu serve.
type Case struct {
	Provider string
	Model    string
	// Effort, when set, replaces --effort for this case on both sides. It
	// is written provider/model#effort, the OpenCode variant syntax.
	Effort string
}

// ProviderInfo describes how the harness reaches a provider.
type ProviderInfo struct {
	KeyEnv string // environment variable holding the API key
	// Target is the real provider base URL the Recording_Proxy forwards to.
	// Both sides get <proxy>/<side> as their base URL, so it must equal the
	// base URL each side would use without redirection (path included).
	Target string
	// OraclePackage is the OpenCode provider package option; empty uses the
	// package OpenCode derives from its catalog.
	OraclePackage string
}

// Providers is the key env var and base URL table (Req 17.9).
var Providers = map[string]ProviderInfo{
	"anthropic":  {KeyEnv: "ANTHROPIC_API_KEY", Target: "https://api.anthropic.com/v1"},
	"openai":     {KeyEnv: "OPENAI_API_KEY", Target: "https://api.openai.com/v1"},
	"google":     {KeyEnv: "GEMINI_API_KEY", Target: "https://generativelanguage.googleapis.com/v1beta"},
	"deepseek":   {KeyEnv: "DEEPSEEK_API_KEY", Target: "https://api.deepseek.com"},
	"groq":       {KeyEnv: "GROQ_API_KEY", Target: "https://api.groq.com/openai/v1"},
	"openrouter": {KeyEnv: "OPENROUTER_API_KEY", Target: "https://openrouter.ai/api/v1"},
}

// KeyEnvNames lists the key variables in a fixed order.
var KeyEnvNames = []string{
	"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY",
	"DEEPSEEK_API_KEY", "GROQ_API_KEY", "OPENROUTER_API_KEY",
}

// DefaultCases are the cases run when no list is given (Req 17.10). The model
// ids exist in the models.dev catalog that both OpenCode and Bellu read
// (checked 2026-12-23): claude-sonnet-4-5, gpt-5 and gemini-3-pro-preview of
// the requirement are not in it, so claude-sonnet-5, gpt-5.4 and
// gemini-3.1-pro-preview stand in, and deepseek-reasoner became
// deepseek-v4-pro. Use --cases for other ids.
//
// models.dev now marks gemini-2.5-flash deprecated, and OpenCode refuses
// deprecated models, so gemini-2.5-flash-lite (same budget_tokens reasoning)
// stands in. A case runs at medium unless the model lacks it in OpenCode:
// deepseek-v4-pro offers low, high and max, and a budget_tokens Gemini 2.5
// model only the budget variants high and max, so those run at high.
var DefaultCases = []Case{
	{Provider: "anthropic", Model: "claude-sonnet-4-6"},
	{Provider: "anthropic", Model: "claude-sonnet-5"},
	{Provider: "openai", Model: "gpt-5.4"},
	{Provider: "google", Model: "gemini-2.5-flash-lite", Effort: "high"},
	{Provider: "google", Model: "gemini-3.1-pro-preview"},
	{Provider: "deepseek", Model: "deepseek-v4-pro", Effort: "high"},
	{Provider: "groq", Model: "openai/gpt-oss-120b"},
	{Provider: "openrouter", Model: "anthropic/claude-sonnet-4.6"},
}

// ParseCases parses "provider/model[#effort][,provider/model[#effort]...]".
// The model id may contain slashes; the provider is the part before the
// first one.
func ParseCases(s string) ([]Case, error) {
	var out []Case
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		spec, effort, _ := strings.Cut(part, "#")
		p, m, ok := strings.Cut(spec, "/")
		if !ok || m == "" {
			return nil, fmt.Errorf("case %q: want provider/model", part)
		}
		if _, known := Providers[p]; !known {
			return nil, fmt.Errorf("case %q: unknown provider %q", part, p)
		}
		out = append(out, Case{Provider: p, Model: m, Effort: effort})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no cases in %q", s)
	}
	return out, nil
}

func (c Case) String() string {
	if c.Effort != "" {
		return c.Provider + "/" + c.Model + "#" + c.Effort
	}
	return c.Provider + "/" + c.Model
}

// EffortOr is the case effort, or def when the case names none.
func (c Case) EffortOr(def string) string {
	if c.Effort != "" {
		return c.Effort
	}
	return def
}

// SkipReason returns why c cannot run, or "" when it can: no key in the
// environment (Req 17.8) or a provider bellu cannot be redirected for.
func (c Case) SkipReason(getenv func(string) string) string {
	info, ok := Providers[c.Provider]
	if !ok {
		return "unknown provider " + c.Provider
	}
	if getenv(info.KeyEnv) == "" {
		return "no " + info.KeyEnv
	}
	if !Redirectable(c.Provider) {
		return "bellu cannot redirect " + c.Provider
	}
	return ""
}

// Prompt asks for two separate read calls so tool schema, tool ids, text
// between calls and replayed reasoning appear.
const Prompt = "Use the read tool to read hello.txt, then use the read tool again to read world.txt. " +
	"Make two separate tool calls, one file each. Then reply with the single word done."

// fixtureFiles are written into each side's project directory.
var fixtureFiles = map[string]string{
	"hello.txt": "hello\n",
	"world.txt": "world\n",
}

func writeFixture(dir string) error {
	for name, body := range fixtureFiles {
		if err := os.WriteFile(dir+"/"+name, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}
