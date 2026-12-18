package local

// OllamaID is the provider id of a local Ollama server.
const OllamaID = "ollama"

// OllamaBaseURL is the default address of Ollama's OpenAI-compatible API.
const OllamaBaseURL = "http://127.0.0.1:11434/v1"

// NewOllama returns the Ollama provider. Ollama takes no key.
func NewOllama(cfg Config) *Provider {
	return newProvider(preset{id: OllamaID, name: "Ollama", base: OllamaBaseURL}, cfg)
}
