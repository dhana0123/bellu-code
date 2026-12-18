package local

// VLLMID is the provider id of a local vLLM server.
const VLLMID = "vllm"

// VLLMBaseURL is the default address of vLLM's OpenAI-compatible API.
const VLLMBaseURL = "http://127.0.0.1:8000/v1"

// NewVLLM returns the vLLM provider. A vLLM server may be started with an
// API key; a stored key is then sent, and none is required.
func NewVLLM(cfg Config) *Provider {
	return newProvider(preset{id: VLLMID, name: "vLLM", base: VLLMBaseURL, usesKey: true}, cfg)
}
