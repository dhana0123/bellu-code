package route

import (
	"regexp"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Provider ids whose adapters choose between Chat Completions and Responses
// per model.
const (
	ProviderAzure   = "azure"
	ProviderXAI     = "xai"
	ProviderCopilot = "github-copilot"
)

// Route packages used to pick reasoning variants for each protocol.
const (
	pkgAzureResponses   = Prefix + "azure/responses"
	pkgAzureChat        = Prefix + "azure/chat"
	pkgXAIResponses     = Prefix + "xai"
	pkgCompat           = Prefix + "openai-compatible"
	pkgCompatResponses  = Prefix + "openai-compatible-responses"
	copilotOpenAIPkg    = Prefix + "openai"
	copilotChatOnlyID   = "gpt-5-chat-latest"
	copilotGPT5MiniPref = "gpt-5-mini"
)

var gptMajor = regexp.MustCompile(`^gpt-(\d+)`)

// Select returns the wire API and the route package for a model of azure, xai
// or github-copilot. It ports the route choice of OpenCode: Azure and xAI call
// Responses unless the catalog says the model speaks chat completions
// (RESPONSES_BY_DEFAULT, shape "completions"); Copilot sends GPT-5 and later
// (except GPT-5 mini), Grok and MAI Code models to Responses and the rest to
// chat completions (github-copilot/models.ts fallbackEndpoint). info may be
// nil. Other providers get chat completions.
func Select(providerID, modelID string, info *provider.ModelInfo) (API, string) {
	switch providerID {
	case ProviderAzure:
		if catalogAPI(providerID, info) == APIChat {
			return APIChat, pkgAzureChat
		}
		return APIResponses, pkgAzureResponses
	case ProviderXAI:
		if catalogAPI(providerID, info) == APIChat {
			return APIChat, pkgCompat
		}
		return APIResponses, pkgXAIResponses
	case ProviderCopilot:
		if info != nil && info.Package == copilotOpenAIPkg {
			return APIResponses, pkgCompatResponses
		}
		if CopilotResponses(modelID) {
			return APIResponses, pkgCompatResponses
		}
		return APIChat, pkgCompat
	}
	return APIChat, pkgCompat
}

// catalogAPI is the API of the catalog package of a model of providerID, or ""
// when the catalog gave none for that provider. Packages with a protocol the
// adapter cannot speak (Claude on Azure) count as chat.
func catalogAPI(providerID string, info *provider.ModelInfo) API {
	if info == nil {
		return ""
	}
	if info.Package == pkgCompat {
		return APIChat
	}
	spec, ok := Packages[info.Package]
	if !ok || spec.Provider != providerID || spec.Kind != KindLanguage {
		return ""
	}
	if spec.API == APIResponses {
		return APIResponses
	}
	return APIChat
}

// CopilotResponses reports whether Copilot serves a model only on /responses
// when the live model list gives no endpoints.
func CopilotResponses(modelID string) bool {
	id := modelID
	if id == copilotChatOnlyID {
		return false
	}
	if m := gptMajor.FindStringSubmatch(id); m != nil {
		n := 0
		for _, c := range m[1] {
			n = n*10 + int(c-'0')
		}
		return n >= 5 && !strings.HasPrefix(id, copilotGPT5MiniPref)
	}
	return strings.HasPrefix(id, "grok-") || strings.HasPrefix(id, "mai-code-")
}

// Retarget returns req with its model info package set to pkg, so reasoning
// variants follow the protocol that was chosen. A request without info is
// returned unchanged; the adapter then uses its own default package.
func Retarget(req provider.Request, pkg string) provider.Request {
	if req.Info == nil {
		return req
	}
	info := *req.Info
	info.Package = pkg
	req.Info = &info
	return req
}
