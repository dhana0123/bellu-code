package agent

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// ErrNoUserMessage is returned when the history has no user message.
var ErrNoUserMessage = errors.New("agent: history has no user message")

// RequestInput is everything BuildRequest needs.
type RequestInput struct {
	Agent Agent
	// Model is the "provider/model" string sent as Request.Model.
	Model string
	// Instructions are the discovered instruction files in render order.
	// They form the Instruction_Baseline when Baseline is empty.
	Instructions []InstructionFile
	// Entries are all instruction entries of the step (see
	// InstructionEntries). When set they replace Instructions as the
	// Instruction_Baseline source.
	Entries []InstructionEntry
	// Baseline is the session's stored Instruction_Baseline, already
	// rendered. When set it is sent instead of Instructions, so that later
	// instruction changes reach the model only through the history.
	Baseline string
	// History holds all stored messages of the session in order, ending
	// with the user message of the turn (already committed).
	History []session.MessageWithParts
	// Tools are all tools on offer: built-in tools and the tools of
	// connected MCP servers.
	Tools []provider.ToolSpec
	// MaxOut is the output token limit, 0 for the provider default.
	MaxOut int
	// Options are provider specific options.
	Options map[string]any
	// Images reports that the model accepts image input. When false, image
	// attachments become a text note naming the file.
	Images bool
}

// BuildRequest assembles a provider request. The system blocks come in a
// fixed order: the agent prompt, the tool guidance, the Instruction_Baseline;
// empty blocks are left out. Tools are those enabled for the agent, built-in
// tools in DefaultTools order and then the other (MCP) tools sorted by name.
// The messages are the history from the last compaction onward, ending with
// the user message; instruction updates and synthetic messages are part of
// the history and never of the system blocks. Consecutive steps over the
// same inputs therefore share a byte-identical system and tool prefix. The
// messages are never changed.
func BuildRequest(in RequestInput) (provider.Request, error) {
	history := FromLastCompaction(in.History)
	if lastUser(history) < 0 {
		return provider.Request{}, ErrNoUserMessage
	}

	tools := FilterTools(in.Agent, in.Tools)
	providerID, modelID := splitModel(in.Model)
	req := provider.Request{
		Model:    in.Model,
		System:   SystemBlocks(in),
		Messages: modelMessages(history, in.Images, providerID, modelID),
		Tools:    tools,
		MaxOut:   in.MaxOut,
		Options:  in.Options,
	}
	return req, nil
}

// SystemBlocks returns the system blocks of a request for in: the agent
// prompt, the tool guidance, the Instruction_Baseline, in that order, empty
// blocks left out. BuildRequest and the session.system route share it.
func SystemBlocks(in RequestInput) []string {
	tools := FilterTools(in.Agent, in.Tools)
	baseline := in.Baseline
	if baseline == "" && in.Entries != nil {
		baseline = RenderEntries(in.Entries)
	} else if baseline == "" {
		baseline = RenderInstructions(in.Instructions)
	}
	var system []string
	for _, b := range []string{in.Agent.Prompt, toolGuidance(tools), baseline} {
		if b != "" {
			system = append(system, b)
		}
	}
	return system
}

// ModelMessages returns the provider messages the model sees for history:
// the messages after the last compaction, preceded by the compaction summary
// when there is one. images tells whether the model accepts image input.
// providerID and modelID name the model of the request: only assistant
// messages recorded with both get their signed thinking in Message.Blocks.
// BuildRequest and the session.model_messages route share it.
func ModelMessages(history []session.MessageWithParts, images bool, providerID, modelID string) []provider.Message {
	return modelMessages(FromLastCompaction(history), images, providerID, modelID)
}

func modelMessages(h CompactedHistory, images bool, providerID, modelID string) []provider.Message {
	return toProviderMessagesImages(h.Summary, h.messages, images, providerID, modelID)
}

// RenderInstructions renders instruction files as one system block, each
// file headed by its path, in the given order. No files render as "".
func RenderInstructions(files []InstructionFile) string {
	return RenderEntries(FileEntries(files))
}

// builtinRank maps each DefaultTools name to its position.
var builtinRank = func() map[string]int {
	m := make(map[string]int, len(DefaultTools))
	for i, n := range DefaultTools {
		m[n] = i
	}
	return m
}()

// FilterTools keeps the tools enabled for the agent, one per name (the first
// given wins), and orders them: built-in tools in DefaultTools order, then
// the other tools sorted by name. The result does not depend on the order
// of tools.
func FilterTools(a Agent, tools []provider.ToolSpec) []provider.ToolSpec {
	out := make([]provider.ToolSpec, 0, len(tools))
	seen := make(map[string]bool, len(tools))
	for _, t := range tools {
		if seen[t.Name] || !a.ToolEnabled(t.Name) {
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, bi := builtinRank[out[i].Name]
		rj, bj := builtinRank[out[j].Name]
		switch {
		case bi && bj:
			return ri < rj
		case bi != bj:
			return bi
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// CompactedHistory is the part of a history that the model sees.
type CompactedHistory struct {
	// Summary is the text of the last compaction, empty when none exists.
	Summary string
	// messages are the messages after the summarized ones.
	messages []session.MessageWithParts
}

// Messages returns the messages after the compaction.
func (h CompactedHistory) Messages() []session.MessageWithParts { return h.messages }

type compactionData struct {
	Summary          string `json:"summary"`
	ThroughMessageID string `json:"through_message_id"`
}

// FromLastCompaction returns the history from the last compaction entry
// onward: the summary and the messages that follow the last summarized
// message. Without a compaction part the whole history is returned.
func FromLastCompaction(msgs []session.MessageWithParts) CompactedHistory {
	idx := -1
	var cd compactionData
	for i := len(msgs) - 1; i >= 0 && idx < 0; i-- {
		for j := len(msgs[i].Parts) - 1; j >= 0; j-- {
			p := msgs[i].Parts[j]
			if p.Type != session.PartCompaction {
				continue
			}
			var d compactionData
			if json.Unmarshal(p.Data, &d) != nil {
				continue
			}
			idx, cd = i, d
			break
		}
	}
	if idx < 0 {
		return CompactedHistory{messages: msgs}
	}
	start := 0
	for i, m := range msgs {
		if m.Message.ID == cd.ThroughMessageID {
			start = i + 1
		}
	}
	rest := make([]session.MessageWithParts, 0, len(msgs)-start)
	for i := start; i < len(msgs); i++ {
		if i == idx {
			continue // the message carrying the compaction part
		}
		rest = append(rest, msgs[i])
	}
	return CompactedHistory{Summary: cd.Summary, messages: rest}
}

func lastUser(h CompactedHistory) int {
	for i := len(h.messages) - 1; i >= 0; i-- {
		if h.messages[i].Message.Role == session.RoleUser {
			return i
		}
	}
	return -1
}

type toolData struct {
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
	Status string          `json:"status"`
	Output string          `json:"output"`
	Error  string          `json:"error"`
	// Metadata is the tool result metadata. A tool that returns an image
	// (the read tool on an image file) stores mime, base64 and name here.
	Metadata map[string]any `json:"metadata"`
}

type textData struct {
	Text string `json:"text"`
	Name string `json:"name"`
}

type reasoningData struct {
	Text     string `json:"text"`
	Redacted bool   `json:"redacted"`
}

// toProviderMessages converts msgs without images and without thinking
// replay (no provider and model match).
func toProviderMessages(summary string, msgs []session.MessageWithParts) []provider.Message {
	return toProviderMessagesImages(summary, msgs, false, "", "")
}

// toProviderMessagesImages is toProviderMessages with the model's image
// capability: image attachments of user messages go to Message.Images when
// images is true, and become a text note otherwise. providerID and modelID
// select the assistant messages whose thinking is replayed (see
// appendAssistant).
func toProviderMessagesImages(summary string, msgs []session.MessageWithParts, images bool, providerID, modelID string) []provider.Message {
	var out []provider.Message
	if summary != "" {
		out = append(out, provider.Message{
			Role: provider.RoleUser,
			Text: "Summary of the earlier conversation:\n" + summary,
		})
	}
	for _, m := range msgs {
		switch m.Message.Role {
		case session.RoleUser:
			t, imgs := userContent(m.Parts, images)
			if t != "" || len(imgs) > 0 {
				um := provider.Message{Role: provider.RoleUser, Text: t, Images: imgs}
				if !m.Message.Synthetic {
					// The recorded effort lets adapters with per-message
					// effort updates place a marker where it changed.
					um.Effort, _ = provider.ParseEffort(m.Message.ReasoningEffort)
					um.EffortSet = true
				}
				out = append(out, um)
			}
		case session.RoleAssistant:
			out = appendAssistantImages(out, m, images, providerID, modelID)
		}
	}
	return out
}

func userContent(parts []session.Part, images bool) (string, []provider.Image) {
	var texts []string
	var imgs []provider.Image
	for _, p := range parts {
		var d textData
		_ = json.Unmarshal(p.Data, &d)
		switch p.Type {
		case session.PartText:
			texts = append(texts, d.Text)
		case session.PartAttachment:
			var a AttachmentData
			_ = json.Unmarshal(p.Data, &a)
			switch a.Kind {
			case AttachmentText:
				content := a.Text
				if content == "" && a.Path != "" {
					if b, err := os.ReadFile(a.Path); err == nil {
						content = string(b)
					} else {
						texts = append(texts, "[attachment not readable: "+a.Name+"]")
						continue
					}
				}
				texts = append(texts, InlineText(a.Name, content))
			case AttachmentImage:
				var data []byte
				if a.Data != "" {
					data, _ = base64.StdEncoding.DecodeString(a.Data)
				} else if a.Path != "" {
					data, _ = os.ReadFile(a.Path)
				}
				if images && len(data) > 0 {
					imgs = append(imgs, provider.Image{MediaType: a.Mime, Data: data})
				} else if images {
					texts = append(texts, "[image attachment not readable: "+a.Name+"]")
				} else {
					texts = append(texts, "[image attachment not sent, the model does not accept images: "+a.Name+"]")
				}
			default:
				if a.Name != "" {
					texts = append(texts, "[attachment: "+a.Name+"]")
				}
			}
		}
	}
	return strings.Join(texts, "\n"), imgs
}

// appendAssistant adds one assistant message with its tool calls, then one
// tool-result message per call. A call that never finished gets an error
// result so that every call has a result.
//
// Blocks holds the message content in stored part order: text, tool_use
// and, only when the message was recorded with providerID and modelID,
// each signed reasoning part as a thinking block and each redacted part as
// a redacted_thinking block (Req 6.1-6.5). Text and ToolCalls do not
// depend on the reasoning parts, so adapters that ignore Blocks send what
// they sent before. A message with no text and no tool call is left out
// whole, reasoning included (Req 6.8).
func appendAssistant(out []provider.Message, m session.MessageWithParts, providerID, modelID string) []provider.Message {
	return appendAssistantImages(out, m, false, providerID, modelID)
}

// appendAssistantImages is appendAssistant with the model's image
// capability, which decides whether tool result images are sent or replaced
// by a text note.
func appendAssistantImages(out []provider.Message, m session.MessageWithParts, images bool, providerID, modelID string) []provider.Message {
	replay := m.Message.ProviderID == providerID && m.Message.ModelID == modelID
	var texts []string
	var calls []provider.ToolCall
	var blocks []provider.Block
	var results []provider.Message
	for _, p := range m.Parts {
		switch p.Type {
		case session.PartText:
			var d textData
			_ = json.Unmarshal(p.Data, &d)
			if d.Text != "" {
				texts = append(texts, d.Text)
				blocks = append(blocks, provider.Block{Kind: provider.BlockText, Text: d.Text})
			}
		case session.PartReasoning:
			if !replay || p.Secret == nil {
				continue
			}
			var d reasoningData
			if json.Unmarshal(p.Data, &d) != nil {
				continue
			}
			switch {
			case d.Redacted:
				if p.Secret.RedactedData != "" {
					blocks = append(blocks, provider.Block{Kind: provider.BlockRedacted, Data: p.Secret.RedactedData})
				}
			case p.Secret.Signature != "":
				blocks = append(blocks, provider.Block{Kind: provider.BlockThinking, Text: d.Text, Signature: p.Secret.Signature})
			}
		case session.PartTool:
			var d toolData
			if json.Unmarshal(p.Data, &d) != nil || p.CallID == "" {
				continue
			}
			args := []byte(d.Input)
			if len(args) == 0 {
				args = []byte("{}")
			}
			call := provider.ToolCall{ID: p.CallID, Name: d.Tool, Arguments: args}
			calls = append(calls, call)
			blocks = append(blocks, provider.Block{Kind: provider.BlockToolUse, Call: &call})
			results = append(results, toolResult(p.CallID, d, images))
		}
	}
	if len(texts) == 0 && len(calls) == 0 {
		return out
	}
	out = append(out, provider.Message{
		Role:      provider.RoleAssistant,
		Text:      strings.Join(texts, "\n"),
		ToolCalls: calls,
		Blocks:    blocks,
	})
	return append(out, results...)
}

func toolResult(callID string, d toolData, images bool) provider.Message {
	m := provider.Message{Role: provider.RoleToolResult, ToolCallID: callID}
	switch d.Status {
	case "completed":
		m.Text = d.Output
		if img, note, ok := toolImage(d.Metadata, images); ok {
			m.ToolImages = append(m.ToolImages, img)
		} else if note != "" {
			m.Text = strings.TrimRight(m.Text, "\n") + "\n" + note
			m.Text = strings.TrimLeft(m.Text, "\n")
		}
	case "error":
		m.IsError, m.Text = true, orDefault(d.Error, "tool failed")
	case "denied":
		m.IsError, m.Text = true, orDefault(d.Error, "permission denied")
	case "rejected":
		m.IsError, m.Text = true, orDefault(d.Error, "the user rejected this tool call")
	default: // pending, awaiting_permission, running: the turn ended first
		m.IsError, m.Text = true, "tool call was interrupted before it finished"
	}
	return m
}

// toolImage reads an image from tool result metadata (mime, base64, name).
// It returns the image when the model accepts images, or a text note naming
// the omitted image when it does not. PDFs and results without media give
// neither.
func toolImage(meta map[string]any, images bool) (provider.Image, string, bool) {
	mime, _ := meta["mime"].(string)
	b64, _ := meta["base64"].(string)
	if !strings.HasPrefix(mime, "image/") || b64 == "" {
		return provider.Image{}, "", false
	}
	name, _ := meta["name"].(string)
	if !images {
		return provider.Image{}, "[tool result image not sent, the model does not accept images: " + name + "]", false
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 {
		return provider.Image{}, "[tool result image not readable: " + name + "]", false
	}
	return provider.Image{MediaType: mime, Data: data}, "", true
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// affinityID is the id that groups the model requests of s for provider
// prompt caching: a subagent child shares its parent's id, a fork its
// source's id.
func affinityID(s session.Session) string {
	switch {
	case s.ParentID != "":
		return s.ParentID
	case s.ForkedFrom != "":
		return s.ForkedFrom
	}
	return s.ID
}
