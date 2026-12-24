package agent

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Context usage categories, in display order.
const (
	UsageSystem       = "system"       // agent prompt, environment and date
	UsageTools        = "tools"        // built-in tool definitions and tool guidance
	UsageRules        = "rules"        // instruction files such as AGENTS.md
	UsageSkills       = "skills"       // the skill tool and its skill list
	UsageMCP          = "mcp"          // tools of MCP servers and plugins
	UsageSubagents    = "subagents"    // the subagent tool and its agent list
	UsageConversation = "conversation" // the history from the last compaction
)

// UsageKinds lists the categories in display order.
var UsageKinds = []string{UsageSystem, UsageTools, UsageRules, UsageSkills, UsageMCP, UsageSubagents, UsageConversation}

// ContextUsagePart is the estimated size of one category of the next request.
type ContextUsagePart struct {
	Kind   string `json:"kind" jsonschema:"One of system, tools, rules, skills, mcp, subagents, conversation"`
	Tokens int    `json:"tokens"`
}

// ContextUsageInput is what the next request of a session would be built from.
type ContextUsageInput struct {
	Agent Agent
	// ProviderID and ModelID pick the agent's prompt variant; empty for the default.
	ProviderID, ModelID string
	// ModelName and ModelFamily are the catalog name and family of the model, when known.
	ModelName, ModelFamily string
	// Entries are the instruction entries the Instruction_Baseline holds
	// (the stored baseline, or the current entries before the first turn).
	Entries []InstructionEntry
	History []session.MessageWithParts
	Tools   []provider.ToolSpec
}

// ContextUsage estimates, by category, the size of the next model request.
// Categories are measured at len(bytes)/4. When the provider reported the
// input tokens of the last step, the total follows that count (see
// EstimateTokens) and the conversation takes the remainder, so the parts add
// up to the total. measured reports whether such a count was used.
func ContextUsage(in ContextUsageInput) (parts []ContextUsagePart, total int, measured bool) {
	bytes := map[string]int{}
	tools := FilterTools(in.Agent, in.Tools)
	bytes[UsageSystem] += len(promptForModel(in.Agent, in.ProviderID, in.ModelID, in.ModelName, in.ModelFamily))
	for _, e := range in.Entries {
		if strings.HasPrefix(e.Key, EntryFilePrefix) {
			bytes[UsageRules] += len(e.Render())
		} else {
			bytes[UsageSystem] += len(e.Render())
		}
	}
	bytes[UsageTools] += len(toolGuidance(tools))
	builtin := map[string]bool{}
	for _, n := range DefaultTools {
		builtin[n] = true
	}
	for _, t := range tools {
		n := specBytes(t)
		switch {
		case t.Name == "skill":
			bytes[UsageSkills] += n
		case t.Name == "subagent":
			bytes[UsageSubagents] += n
		case builtin[t.Name]:
			bytes[UsageTools] += n
		default:
			bytes[UsageMCP] += n
		}
	}
	history := FromLastCompaction(in.History)
	conv := len(history.Summary)
	for _, m := range history.messages {
		conv += contentBytes(m)
	}
	fixed := 0
	for _, k := range UsageKinds[:len(UsageKinds)-1] {
		fixed += bytes[k] / 4
	}
	total = fixed + conv/4
	for i := len(history.messages) - 1; i >= 0; i-- {
		m := history.messages[i].Message
		if m.Role == session.RoleAssistant && m.TokensInput != nil && *m.TokensInput > 0 {
			measured = true
			break
		}
	}
	convTokens := conv / 4
	if measured {
		if est := EstimateTokens(history); est > fixed {
			total, convTokens = est, est-fixed
		} else {
			total, convTokens = fixed, 0
		}
	}
	for _, k := range UsageKinds {
		n := bytes[k] / 4
		if k == UsageConversation {
			n = convTokens
		}
		parts = append(parts, ContextUsagePart{Kind: k, Tokens: n})
	}
	return parts, total, measured
}

// specBytes is the size of a tool definition as a provider sends it.
func specBytes(t provider.ToolSpec) int {
	schema, _ := json.Marshal(t.Schema)
	return len(t.Name) + len(t.Description) + len(schema)
}

// SessionStats is the usage summary of a session, a fold over its messages.
type SessionStats struct {
	Input             int64   `json:"input"`
	Output            int64   `json:"output"`
	Reasoning         int64   `json:"reasoning"`
	CacheRead         int64   `json:"cache_read"`
	CacheWrite        int64   `json:"cache_write"`
	UserMessages      int     `json:"user_messages"`
	AssistantMessages int     `json:"assistant_messages"`
	Cost              float64 `json:"cost"`
	Created           int64   `json:"created"`
	LastActivity      int64   `json:"last_activity"`
}

// Stats sums token counts and cost over the assistant messages (absent
// counts are zero), counts messages by role, and reports the session's
// creation time and the newest time_created or time_completed of any message
// (the session's creation time when there are none).
func Stats(msgs []session.MessageWithParts, sess session.Session) SessionStats {
	st := SessionStats{Created: sess.TimeCreated, LastActivity: sess.TimeCreated}
	add := func(dst *int64, v *int64) {
		if v != nil {
			*dst += *v
		}
	}
	for i, mp := range msgs {
		m := mp.Message
		switch m.Role {
		case session.RoleUser:
			st.UserMessages++
		case session.RoleAssistant:
			st.AssistantMessages++
			add(&st.Input, m.TokensInput)
			add(&st.Output, m.TokensOutput)
			add(&st.Reasoning, m.TokensReasoning)
			add(&st.CacheRead, m.TokensCacheRead)
			add(&st.CacheWrite, m.TokensCacheWrite)
			if m.Cost != nil {
				st.Cost += *m.Cost
			}
		}
		if i == 0 {
			st.LastActivity = m.TimeCreated
		}
		if m.TimeCreated > st.LastActivity {
			st.LastActivity = m.TimeCreated
		}
		if m.TimeCompleted != nil && *m.TimeCompleted > st.LastActivity {
			st.LastActivity = *m.TimeCompleted
		}
	}
	return st
}
