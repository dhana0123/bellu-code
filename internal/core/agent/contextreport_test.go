package agent

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestContextUsageCategories(t *testing.T) {
	in := ContextUsageInput{
		Agent: Agent{Name: "build", Prompt: strings.Repeat("p", 400)},
		Entries: []InstructionEntry{
			{Key: EntryFilePrefix + "/x/AGENTS.md", Value: strings.Repeat("r", 800)},
			{Key: EntryDate, Value: "2026-01-01"},
		},
		Tools: []provider.ToolSpec{
			{Name: "read", Description: strings.Repeat("t", 400)},
			{Name: "skill", Description: strings.Repeat("s", 400)},
			{Name: "subagent", Description: strings.Repeat("a", 400)},
			{Name: "docs_search", Description: strings.Repeat("m", 400)},
		},
	}
	parts, total, measured := ContextUsage(in)
	if measured {
		t.Fatal("no reported count, want measured=false")
	}
	by := map[string]int{}
	sum := 0
	for _, p := range parts {
		by[p.Kind] = p.Tokens
		sum += p.Tokens
	}
	if sum != total {
		t.Fatalf("parts add to %d, total %d", sum, total)
	}
	for _, k := range []string{UsageSystem, UsageRules, UsageTools, UsageSkills, UsageSubagents, UsageMCP} {
		if by[k] < 90 {
			t.Errorf("%s = %d, want about 100+", k, by[k])
		}
	}
	if by[UsageConversation] != 0 {
		t.Errorf("conversation = %d, want 0", by[UsageConversation])
	}
}

func TestContextUsageUsesReportedTokens(t *testing.T) {
	n := int64(5000)
	in := ContextUsageInput{
		Agent: Agent{Prompt: "hi"},
		History: []session.MessageWithParts{
			{Message: session.Message{ID: "u", Role: session.RoleUser}},
			{Message: session.Message{ID: "a", Role: session.RoleAssistant, TokensInput: &n}},
		},
	}
	parts, total, measured := ContextUsage(in)
	if !measured || total < 5000 {
		t.Fatalf("total %d measured %v", total, measured)
	}
	if parts[len(parts)-1].Tokens <= 4900 {
		t.Fatalf("conversation should take the remainder: %+v", parts)
	}
}
