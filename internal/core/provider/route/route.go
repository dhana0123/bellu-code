package route

import "github.com/dhana0123/bellu-code/internal/core/catalog"

// API names the wire protocol, as in provider-packages.generated.ts.
type API string

const (
	APIChat        API = "chat-completions"
	APIMistralChat API = "mistral-chat"
	APIResponses   API = "responses"
	APIMessages    API = "messages"
	APIGenerate    API = "generate-content"
	APIConverse    API = "converse"
	// APICohereChat has no adapter, so it is not routable.
	APICohereChat API = "cohere-chat"
)

// Kind is the model kind a package serves.
type Kind string

const (
	KindLanguage Kind = "language"
	KindCustom   Kind = "custom" // needs a custom SDK

	KindImage         Kind = "image"
	KindVideo         Kind = "video"
	KindDecision      Kind = "decision"
	KindEmbedding     Kind = "embedding"
	KindSpeech        Kind = "speech"
	KindTranscription Kind = "transcription"
)

// Auth is how a package authenticates.
type Auth string

const (
	AuthAPIKey      Auth = "api-key"
	AuthToken       Auth = "auth-token"
	AuthSigV4       Auth = "sigv4"
	AuthAccessToken Auth = "access-token" // Google OAuth access token (Vertex)
	AuthGateway     Auth = "gateway"      // gateway or account settings
)

// Adapter names the adapter that serves an API.
type Adapter string

const (
	AdapterAnthropic    Adapter = "anthropic"
	AdapterOpenAI       Adapter = "openai"
	AdapterGoogle       Adapter = "google"
	AdapterBedrock      Adapter = "bedrock"
	AdapterOpenAICompat Adapter = "openaicompat"
)

// Spec describes one native package.
type Spec struct {
	Provider string
	API      API
	Kind     Kind
	Auth     Auth
}

// Compat carries the catalog compatibility hints of a model.
type Compat struct {
	ReasoningField string // from catalog `interleaved`
	MaxTokensField string // "max_tokens" | "max_completion_tokens"
}

// Route is the resolved package, API and base URL of a model.
type Route struct {
	Package string
	API     API
	BaseURL string // "" when the adapter builds its own URL
	Compat  Compat
}

// packageCompat are the compatibility defaults a native package declares for
// every model it serves (the compatibility option of the OpenCode provider
// files groq.ts, cerebras.ts, deepinfra.ts, togetherai.ts and deepseek.ts).
// A catalog value of the model wins over them.
var packageCompat = map[string]Compat{
	Prefix + "groq":       {MaxTokensField: "max_completion_tokens", ReasoningField: "reasoning"},
	Prefix + "cerebras":   {MaxTokensField: "max_tokens", ReasoningField: "reasoning"},
	Prefix + "deepinfra":  {MaxTokensField: "max_tokens", ReasoningField: "reasoning_content"},
	Prefix + "togetherai": {MaxTokensField: "max_tokens"},
	Prefix + "deepseek":   {MaxTokensField: "max_tokens"},
}

// compatFor is the catalog compatibility of m over the defaults of pkg.
func compatFor(pkg string, m catalog.Model) Compat {
	c := packageCompat[pkg]
	if m.ReasoningField != "" {
		c.ReasoningField = m.ReasoningField
	}
	if m.MaxTokensField != "" {
		c.MaxTokensField = m.MaxTokensField
	}
	return c
}

// responsesByDefault are the packages that call the Responses API unless the
// model shape says otherwise (RESPONSES_BY_DEFAULT of v1.ts).
var responsesByDefault = map[string]bool{
	"@ai-sdk/openai": true, "@ai-sdk/azure": true, "@ai-sdk/xai": true,
}

// buildsOwnURL lists the packages whose adapter builds the URL itself.
var buildsOwnURL = map[string]bool{
	Prefix + "amazon-bedrock":         true,
	Prefix + "azure/chat":             true,
	Prefix + "azure/responses":        true,
	Prefix + "cloudflare-ai-gateway":  true,
	Prefix + "cloudflare-workers-ai":  true,
	Prefix + "google-vertex":          true,
	Prefix + "google-vertex/chat":     true,
	Prefix + "google-vertex/mistral":  true,
	Prefix + "google-vertex/messages": true,
}

// Resolve ports route() of models-dev.ts for a v1 catalog model. The API is
// responses when the shape says so (or, with no shape, the npm package calls
// Responses by default), else chat-completions. A package whose protocol is
// fixed (messages, generate-content, converse, mistral-chat) keeps its own API.
// It reports false when the package is unmapped or not routable.
func Resolve(providerID string, m catalog.Model) (Route, bool) {
	npm := m.Route.NPM
	shape := m.Route.Shape
	api := APIChat
	if shape == "responses" || (shape == "" && responsesByDefault[npm]) {
		api = APIResponses
	}
	pkg, ok := Native(npm, Context{ProviderID: providerID, ModelID: m.ID, Shape: shape})
	if !ok {
		return Route{Package: AISDKPrefix + npm, API: api}, false
	}
	spec, known := Packages[pkg]
	if known && spec.API != APIChat && spec.API != APIResponses {
		api = spec.API
	}
	r := Route{
		Package: pkg,
		API:     api,
		Compat:  compatFor(pkg, m),
	}
	if !buildsOwnURL[pkg] {
		r.BaseURL = m.Route.API
	}
	return r, known && Routable(spec)
}

// noAdapterProviders are providers whose packages the generated table lists as
// api-key language packages, but which have no adapter here: gateways that
// dispatch by model id or build their URL from account settings, and Venice's
// custom SDK (Requirement 2.12).
var noAdapterProviders = map[string]bool{
	"vercel-ai-gateway":     true,
	"cloudflare-ai-gateway": true,
	"cloudflare-workers-ai": true,
	"venice":                true,
}

// Routable reports whether a spec has an adapter: language kind, a supported
// auth (bedrock sigv4 is served by the dedicated bedrock adapter) and an API
// with an adapter. Gateway, Vertex access-token and custom SDK packages have
// none.
func Routable(spec Spec) bool {
	if spec.Kind != KindLanguage || noAdapterProviders[spec.Provider] {
		return false
	}
	switch spec.Auth {
	case AuthAPIKey, AuthToken, AuthSigV4:
	default:
		return false
	}
	_, ok := AdapterFor(spec.API)
	return ok
}

// AdapterFor names the adapter that serves an API.
func AdapterFor(a API) (Adapter, bool) {
	switch a {
	case APIChat, APIMistralChat:
		return AdapterOpenAICompat, true
	case APIResponses:
		return AdapterOpenAI, true
	case APIMessages:
		return AdapterAnthropic, true
	case APIGenerate:
		return AdapterGoogle, true
	case APIConverse:
		return AdapterBedrock, true
	}
	return "", false
}
