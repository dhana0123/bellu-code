package variant

import (
	"regexp"
	"strconv"
	"strings"
)

// Protocols whose APIs take a per-message effort update.
const (
	ProtoAnthropicMessages = "anthropic-messages"
	ProtoOpenAIResponses   = "openai-responses"
)

var (
	// claudeIDRe accepts gateway namespaces and Vertex suffixes without
	// reading a snapshot date as a minor version (claude-model.ts).
	claudeIDRe = regexp.MustCompile(`(?:^|[./])claude-([a-z]+)-(\d+)(?:[.-](\d{1,2}))?(?:$|[-:@])`)
	gptIDRe    = regexp.MustCompile(`(?i)(?:^|/)gpt-(\d+)(?:\.\d+)?(?:-|$)`)
)

// SupportsEffortUpdates ports supportsEffortUpdates of OpenCode for the
// model-ID rule of a protocol: Claude Opus 5 and later, Claude 5.1 and later
// of any family (anthropic-messages), and GPT-6 and later
// (openai-responses). Any other protocol or model keeps the top-level
// effort field.
func SupportsEffortUpdates(protocol, modelID string) bool {
	switch protocol {
	case ProtoAnthropicMessages:
		m := claudeIDRe.FindStringSubmatch(strings.ToLower(modelID))
		if m == nil {
			return false
		}
		major, _ := strconv.Atoi(m[2])
		minor := 0
		if m[3] != "" {
			minor, _ = strconv.Atoi(m[3])
		}
		if m[1] == "opus" && major >= 5 {
			return true
		}
		return major > 5 || (major == 5 && minor >= 1)
	case ProtoOpenAIResponses:
		m := gptIDRe.FindStringSubmatch(modelID)
		if m == nil {
			return false
		}
		major, _ := strconv.Atoi(m[1])
		return major >= 6
	}
	return false
}
