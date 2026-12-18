package local

// LMStudioID is the provider id of a local LM Studio server.
const LMStudioID = "lmstudio"

// LMStudioBaseURL is the default address of LM Studio's OpenAI-compatible API.
const LMStudioBaseURL = "http://127.0.0.1:1234/v1"

// NewLMStudio returns the LM Studio provider. LM Studio takes no key.
func NewLMStudio(cfg Config) *Provider {
	return newProvider(preset{id: LMStudioID, name: "LM Studio", base: LMStudioBaseURL}, cfg)
}
