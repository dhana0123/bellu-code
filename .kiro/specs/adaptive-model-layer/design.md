# Design Document: Adaptive Model Layer

## Overview

This design closes the gaps recorded in `docs/opencode-parity.md` (phases A to E and the timeline fix). It ports OpenCode's catalog-driven model layer to Go and keeps the existing agent loop, session store, HTTP server and `build.txt` as they are.

The work has five parts:

1. **Catalog metadata.** `catalog/modelsdev.go` reads what `models-dev/v1.ts` reads: provider `npm`, `api`, `env`; model `reasoning_options`, `interleaved`, `family`, `status`, `provider.{npm,api,shape}`, `limit.input`. The bundled snapshot layout carries the same fields.
2. **Routing.** A new `provider/route` package ports `aisdk-native.ts` (`native`), `provider-packages.generated.ts` and `models-dev.ts` (`route`, `routeCompatibility`). It turns a catalog model into a *Route* (package, API, base URL, compatibility). The adapter for a route is picked from the table in section "Protocol_Registry". Catalog providers become usable through a registry fallback, with no per-provider code.
3. **Reasoning.** A new `provider/variant` package ports `variant.ts` function for function. Adapters stop calling `provider/reasoning` and call `variant.Select` instead. The old package is deleted.
4. **Request shaping.** Output limit from the catalog (`outputLimit` of `model-request.ts`), `max_tokens_field`, reasoning replay and tool call id rules in `openaicompat` (from `openai-chat.ts`), and a Gemini schema normalizer (from `gemini-json-schema.ts`).
5. **Surface.** `GET /api/model` returns each model's effort list. The composer shows that list. `categoryOf` hides `finish` rows with reason `tool_calls`.

### Design decisions

| Decision | Choice | Reason |
|---|---|---|
| Where reasoning options are resolved | In each adapter, from `Request.Info` and `Request.Reasoning` | The adapter knows its wire format and already owns `ReasoningSent`. The agent loop stays unchanged apart from setting two fields. |
| Package identifiers | Same strings as OpenCode (`@opencode/ai/providers/anthropic`, `.../openai-compatible`, ...) | One-to-one comparison with `variant.ts` and its tables. Golden fixtures are produced by OpenCode itself. |
| Requirement 5.7 (unsupported effort) | Clamp, do not reject. Syntactically invalid values keep the existing 400 | `httpapi.promptEffort` already validates the value with `ParseEffort`. Model lists change over time (catalog refresh, model switch in the same request), so rejecting would break stored per-model effort choices. |
| `off` vs `none` | `off` is the user-facing disable value. `none` is accepted as an alias and selects the same `none` variant | Requirement 5.1 lists both. The existing constant `EffortNone = ""` (no effort) stays, so the new value gets the name `EffortNoReasoning`. |
| Dynamic providers | `provider.Registry` gets a fallback factory | The catalog refreshes every 5 minutes. A fixed registration at startup would miss providers that appear later. |
| Old `reasoning` package | Deleted after migration | Requirement 4.19. |
| Provider dialects without an adapter (Venice, SAP, GitLab, watsonx, Vercel gateway, Cloudflare gateway, Vertex) | Ported into `variant` where `variant.ts` has them, but `route` marks them not routable | Requirement 2.12. Porting keeps the tables identical to OpenCode and costs little. |

### Requirement clarifications

The requirements are final. These points describe how the design reads them, where OpenCode's code is more specific than the requirement text.

- **4.3 / 4.4.** For Claude 3.7 and 4.0 to 4.5 (except Opus 4.5) `variant.ts` offers only the variants `high` and `max`, from `budgets()`. `low` and `medium` clamp to `high`. For Opus 4.5 the budget is `min(16000, output-1)` and is absent when that is under 1024.
- **4.8.** On Bedrock the `effort` support of a manual Claude (3.7, 4.0 to 4.5) sends `output_config.effort` without `thinking`. The `budget_tokens` support sends `thinking: enabled` with a budget. Which one applies follows the model's `reasoning_options`, as in `variant.ts`.
- **8.1.** `openai-chat.ts` rewrites Mistral ids inline (strip non-alphanumerics, cut to 9, pad with `0`). That rule can map two ids to one. Requirement 8.5 asks for distinct outputs, so the design uses the collision-free normalizer of `mistral-tool-id.ts` (hash with collision retry, valid ids pass through) for Mistral, and the same wrapper for the other two families.
- **9.2 / 9.3.** `gemini-json-schema.ts` turns a tuple `items` into `prefixItems`, and a cut recursive `$ref` becomes the empty schema `{}`. The design follows that code.
- **5.3 / toggle models.** A toggle-only model has the variants `none` and `thinking`. The effort list shows them as `off` and `medium`. The composer labels such a list "Off / On".

## Architecture

```mermaid
flowchart LR
  subgraph Catalog
    MD[models.dev api.json] --> P[catalog.parseModelsDev]
    SNAP[bundled models.json] --> P
    P --> CM[catalog.Model<br/>+ npm api env supports interleaved]
  end
  CM --> RT[route.Resolve]
  RT --> RTE[route.Route<br/>Package API BaseURL Compat]
  CM --> MI[modelpick.Resolver.Info]
  MI --> RM[agent.ResolvedModel.Info]
  RM --> REQ[provider.Request<br/>Info + Reasoning + MaxOut]
  RTE --> FB[provider.Registry fallback<br/>route.Provider]
  FB --> AD{adapter by API}
  REQ --> AD
  AD -->|messages| ANT[anthropic]
  AD -->|responses| OAI[openai]
  AD -->|generate-content| GOO[google]
  AD -->|converse| BED[bedrock]
  AD -->|chat-completions, mistral-chat| CMP[openaicompat]
  ANT & OAI & GOO & BED & CMP --> VAR[variant.Select + wire translators]
  CM --> HTTP[GET /api/model efforts]
  HTTP --> UI[Composer EffortPicker]
```

### Package layout (mirror of OpenCode)

| OpenCode file | Go file | Contents |
|---|---|---|
| `core/src/models-dev/v1.ts` | `internal/core/catalog/modelsdev.go` | `devProvider`, `devModel`, `reasoningSupports`, `interleavedField`, `costTiers`, effective package/api/shape |
| `core/src/aisdk-native.ts` (`PACKAGES`, `HOSTS`, `native`, `mantle`, `azureChat`) | `internal/core/provider/route/native.go` | `Native(npm, ctx) (string, bool)` |
| `core/src/provider-packages.generated.ts` | `internal/core/provider/route/packages_gen.go` | `Spec{Provider, API, Kind, Auth}` table. Generated by `tools/genpackages` from the TS file |
| `core/src/models-dev.ts` (`route`, `routeCompatibility`, `BUILDS_OWN_URL`) | `internal/core/provider/route/route.go` | `Resolve(model) (Route, bool)`, `Compat` |
| `core/src/variant.ts` | `internal/core/provider/variant/variant.go` | `Resolve`, `protocolFor`, one function per protocol with the same name in Go case (`openaiChat`, `anthropicMessages`, `bedrockConverse`, ...) |
| (adapter lowering in `ai/src/protocols/*.ts`) | `internal/core/provider/variant/wire.go` | `AnthropicWire`, `BedrockWire`, `GoogleWire`, `ResponsesWire`, `ChatWire` |
| `core/src/session/model-request.ts` (`outputLimit`) | `internal/core/agent/outputlimit.go` | `OutputLimitFor` |
| `ai/src/protocols/openai-chat.ts` | `internal/core/provider/openaicompat/{replay,toolid,mistral}.go` | reasoning replay, `reasoning_details`, id rewriting, Mistral rules |
| `ai/src/protocols/utils/mistral-tool-id.ts` | `internal/core/provider/openaicompat/toolid.go` | `idNormalizer` |
| `ai/src/protocols/utils/gemini-json-schema.ts` | `internal/core/provider/google/schema.go` | `NormalizeSchema` |

## Components and Interfaces

### 1. Catalog (Requirement 1)

New fields on the public types. All have `omitempty` so the bundled `models.json` stays valid.

```go
// internal/core/catalog/catalog.go
type Model struct {
	// ... existing fields ...

	Family string `json:"family,omitempty"`
	Status string `json:"status,omitempty"` // "", "alpha", "beta", "deprecated"

	// Route holds the effective routing values: the model-level provider
	// override when set, else the provider value (Requirement 1.4).
	Route RouteFields `json:"route,omitempty"`

	// Reasoning options as models.dev states them (v1 reasoning_options).
	Supports []Support `json:"supports,omitempty"`

	// ReasoningField is the interleaved field to echo back ("" when none).
	ReasoningField string `json:"reasoning_field,omitempty"`

	// MaxTokensField is "max_tokens" or "max_completion_tokens" ("" = unset).
	MaxTokensField string `json:"max_tokens_field,omitempty"`
}

// RouteFields are the SDK package, base URL and API shape of a model.
type RouteFields struct {
	NPM   string `json:"npm,omitempty"`
	API   string `json:"api,omitempty"`   // base URL
	Shape string `json:"shape,omitempty"` // "responses" | "completions" | ""
}

// Support is one reasoning control, in the shape of variant.ts Support.
type Support struct {
	Type      string   `json:"type"`                // "effort" | "toggle" | "budget_tokens"
	Values    []string `json:"values,omitempty"`    // effort values, "default" and null removed
	HasValues bool     `json:"has_values,omitempty"` // distinguishes nil from empty, as variant.ts does
	Min       *int     `json:"min,omitempty"`
	Max       *int     `json:"max,omitempty"`
}

type SnapshotProvider struct {
	Name   string
	NPM    string   // provider-level package
	API    string   // provider-level base URL
	Env    []string // credential variable names
	Models map[string]Model
}
```

`catalog.Support` is the catalog's JSON form. `modelpick` converts it to `provider.Support` (section 3). The catalog package does not import `provider/variant`.

Parser changes in `modelsdev.go` (mirrors `v1.ts`):

```go
type devModel struct {
	// existing fields ...
	Family           string          `json:"family"`
	ReasoningOptions []devReasonOpt  `json:"reasoning_options"`
	Interleaved      json.RawMessage `json:"interleaved"` // bool | string | {field}
	Provider         struct {
		NPM, API, Shape string `json:"npm" ...`
	} `json:"provider"`
}

type devReasonOpt struct {
	Type   string    `json:"type"`
	Values []*string `json:"values"` // null entries allowed
	Min    *int      `json:"min"`
	Max    *int      `json:"max"`
}

// reasoningSupports ports reasoning() of v1.ts: not reasoning -> nil;
// toggle, effort (values without null and "null"; "default" is dropped later
// by Support), budget (min/max when present).
func reasoningSupports(m devModel) []Support

// interleavedField ports the `field` expression of convertModel.
func interleavedField(raw json.RawMessage) string

// effectiveRoute applies the model-level override over the provider value.
func effectiveRoute(p devProvider, m devModel) RouteFields
```

Rules:

- `status == "deprecated"` is excluded. `alpha` and `beta` stay (1.5, 1.6). The status string is stored.
- A field that is absent decodes to its zero value. A model that fails to decode is skipped and the parser continues, as today (1.7).
- The `wireModel` layout (bundled snapshot) gains the same optional fields, and both layouts fill `Model` through one function `finishModel(pid, mid, fields)`. This is the "same parser" of Requirement 1.8: one function builds `Model`, two decoders feed it.
- `Merge` copies the new fields through `clone` (slices cloned). `applyOverride` leaves them alone.
- `limit.input` is already in `Limit`.

### 2. Route and Protocol_Registry (Requirement 2)

```go
// internal/core/provider/route/route.go
package route

// API names the wire protocol, as in provider-packages.generated.ts.
type API string

const (
	APIChat          API = "chat-completions"
	APIMistralChat   API = "mistral-chat"
	APIResponses     API = "responses"
	APIMessages      API = "messages"
	APIGenerate      API = "generate-content"
	APIConverse      API = "converse"
	// Not routable: interactions, cohere-chat, and every non-language kind.
)

type Route struct {
	Package string // "@opencode/ai/providers/..." specifier
	API     API
	BaseURL string // "" when the adapter builds its own URL
	Compat  Compat
}

type Compat struct {
	ReasoningField string // from catalog `interleaved`
	MaxTokensField string // "max_tokens" | "max_completion_tokens"
}

// Resolve ports route() of models-dev.ts for a v1 catalog model (one API):
//   api   = responses if shape=="responses" or (shape=="" and npm in
//           {@ai-sdk/openai, @ai-sdk/azure, @ai-sdk/xai}), else chat-completions
//   pkg   = Native(npm, {providerID, modelID, shape}); an unmapped npm gives
//           "aisdk:"+npm, which is not routable
//   url   = "" for packages in buildsOwnURL, else the effective api
// It returns false when the package is not routable (Requirement 2.8, 2.12).
func Resolve(providerID string, m catalog.Model) (Route, bool)

// Routable reports whether a spec has an adapter: Kind "language", Auth
// "api-key" or "auth-token" (bedrock "sigv4" is served by the dedicated
// bedrock adapter), API in the set above, and the package not in buildsOwnURL.
func Routable(spec Spec) bool

// Adapter names the adapter that serves an API.
func AdapterFor(a API) (Adapter, bool)
```

`catalog` is imported by `route`, not the other way round.

#### Protocol_Registry: npm package to adapter (resolves 2.5)

`Native(npm, ctx)` first checks `HOSTS[providerID][npm]`, then `PACKAGES[npm]`, as `aisdk-native.ts` does. Rows below are the `PACKAGES` table. The `HOSTS` overrides (listed after) pick another package for a specific provider id.

| catalog `npm` | Package (from `PACKAGES`) | API | Adapter |
|---|---|---|---|
| `@ai-sdk/anthropic` | `anthropic` | messages | `anthropic` |
| `@ai-sdk/openai` | `openai` | responses | `openai` |
| `@ai-sdk/google` | `google` | generate-content | `google` |
| `@ai-sdk/amazon-bedrock` | `amazon-bedrock` | converse | `bedrock` |
| `@ai-sdk/openai-compatible` | `openai-compatible` | chat-completions | `openaicompat` |
| `@ai-sdk/alibaba` | `alibaba/chat` | chat-completions | `openaicompat` |
| `@ai-sdk/cerebras` | `cerebras` | chat-completions | `openaicompat` |
| `@ai-sdk/deepinfra` | `deepinfra` | chat-completions | `openaicompat` |
| `@ai-sdk/groq` | `groq` | chat-completions | `openaicompat` |
| `@ai-sdk/togetherai` | `togetherai` | chat-completions | `openaicompat` |
| `@ai-sdk/mistral` | `mistral` | mistral-chat | `openaicompat` (Mistral rules on) |
| `@ai-sdk/xai` | `xai` | responses | dedicated `xai` provider (kept, 2.9) |
| `@ai-sdk/azure` | `azure/responses` or `azure/chat` | responses, chat | dedicated `azure` provider (kept, 2.9) |
| `@openrouter/ai-sdk-provider` | `openrouter` | chat-completions | dedicated `openrouter` provider (kept, 2.9) |
| `@ai-sdk/cohere` | `cohere` | cohere-chat | not routable (no adapter) |
| `@ai-sdk/google-vertex`, `@ai-sdk/google-vertex/anthropic` | `google-vertex`, `google-vertex/messages` | generate-content, messages | not routable (access-token auth, builds own URL) |
| `@ai-sdk/gateway` | `vercel-ai-gateway` | messages | not routable (model-id dispatch) |
| `ai-gateway-provider` | `cloudflare-ai-gateway` | chat-completions | not routable (builds own URL) |
| `venice-ai-sdk-provider` | `venice` | chat-completions | not routable (custom SDK, 2.12) |
| `@jerome-benoit/sap-ai-provider`, `@jerome-benoit/sap-ai-provider-v2`, `gitlab-ai-provider`, `watsonx-ai-provider` | none (`aisdk:`) | - | not routable (2.12) |

`HOSTS` overrides that stay routable (all through `openaicompat` with `chat-completions`, unless noted). The provider ids are catalog provider ids:

| provider id | npm | Package |
|---|---|---|
| `alibaba`, `alibaba-cn`, `alibaba-coding-plan`, `alibaba-coding-plan-cn`, `alibaba-token-plan`, `alibaba-token-plan-cn` | `@ai-sdk/openai-compatible` / `@ai-sdk/anthropic` / `@ai-sdk/openai` | `alibaba/chat` / `alibaba/messages` (anthropic adapter) / `alibaba/responses` (openai adapter) |
| `baseten` | `@ai-sdk/openai-compatible` | `baseten` |
| `cohere` | `@ai-sdk/openai-compatible` | `cohere/chat` |
| `deepseek` | `@ai-sdk/openai-compatible` | `deepseek` |
| `digitalocean` | `@ai-sdk/openai-compatible` | `digitalocean` |
| `fireworks-ai` | `@ai-sdk/openai-compatible` | `fireworks` |
| `kimi-for-coding`, `moonshotai`, `moonshotai-cn` | compatible / anthropic / openai | `moonshot/chat`, `moonshot/messages`, `moonshot/responses` |
| `meta` | compatible / anthropic / openai | `meta/chat`, `meta/messages`, `meta/responses` |
| `minimax`, `minimax-cn`, `minimax-coding-plan`, `minimax-cn-coding-plan` | compatible / anthropic / openai | `minimax/chat`, `minimax/messages`, `minimax/responses` |
| `zai`, `zhipuai` | `@ai-sdk/openai-compatible` | `zai/chat` |
| `zai-coding-plan`, `zhipuai-coding-plan` | compatible / anthropic / openai | `zai-coding-plan/chat`, `/messages`, `/responses` |

Not routable `HOSTS` rows: `cloudflare-ai-gateway`, `cloudflare-workers-ai` (both build their own URL from account settings) and `google-vertex` (access-token auth). All catalog providers with `@ai-sdk/openai-compatible` and no `HOSTS` entry (togetherai, groq-style hosts, nvidia, huggingface and so on) use the `openai-compatible` package with the catalog `api` URL. The live catalog lists 289 such providers.

`packages_gen.go` is generated, not written by hand:

```go
// Code generated by tools/genpackages from provider-packages.generated.ts; DO NOT EDIT.
var Packages = map[string]Spec{
	"@opencode/ai/providers/anthropic": {Provider: "anthropic", API: APIMessages, Kind: KindLanguage, Auth: AuthToken},
	// ...
}
```

#### Registry fallback and `route.Provider`

```go
// internal/core/provider/registry.go
type Fallback func(id string) (Provider, bool)

// SetFallback installs a factory that Get consults when no provider is
// registered under id. Registered providers always win (Requirement 2.9).
func (r *Registry) SetFallback(f Fallback)

func (r *Registry) Get(id string) (Provider, bool) {
	r.mu.RLock()
	p, ok := r.m[id]
	f := r.fallback
	r.mu.RUnlock()
	if ok || f == nil {
		return p, ok
	}
	return f(id)
}
```

`IDs()` and `Available()` keep listing registered providers only. The provider list API already merges catalog providers (`knownProviders`), so catalog providers still appear.

```go
// internal/core/provider/route/provider.go
type Config struct {
	Lookup  func(providerID, modelID string) (catalog.Model, bool)
	Key     func(providerID string) func() string
	Options func(providerID string) config.Provider // providers.<id> from live config
	Client  *http.Client
}

// Factory returns the registry fallback. For provider id P it returns a
// *Provider that reports ID() == P and NeedsCredentials() == true, but only
// when the catalog (or a Custom_Provider in config) has P.
func Factory(c Config) provider.Fallback

// Provider dispatches each request to an adapter built for the model's route.
// Adapters are cached per (provider, package, base URL).
type Provider struct{ /* ... */ }

func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error]
```

`Stream` looks the model up (`Lookup`), calls `route.Resolve`, and picks or builds the adapter:

| API | Constructor |
|---|---|
| chat-completions, mistral-chat | `openaicompat.New(Config{ID: P, BaseURL: route.BaseURL, APIKey: key(P), RequireKey: true, Compat: route.Compat, Mistral: api == mistral-chat})` |
| messages | `anthropic.New(Config{ID: P, BaseURL: route.BaseURL, AuthToken/APIKey: key(P)})` |
| responses | `openai.New(Config{ID: P, BaseURL: route.BaseURL, APIKey: key(P)})` (new `ID` field, default `"openai"`) |
| generate-content | `google.New(Config{ID: P, BaseURL: route.BaseURL, APIKey: key(P)})` |
| converse | not served by the fallback: `amazon-bedrock` is registered by `all.Register` and wins |

If `Resolve` fails, the stream yields `provider.NewError(P, model, 0, KindUnknownModel, "provider package not supported")`.

#### Usable (2.6, 2.8, 3.4)

`modelpick.Resolver.Usable(id)` stays as it is: registered (now including the fallback), `Configured`, and `HasCredentials(id)` when `NeedsCredentials()`. Two additions:

- `route.Provider` implements `provider.Configured`. `Configured()` reports whether at least one model of the provider routes. A provider whose models are all unroutable (watsonx, SAP, GitLab, Venice) is therefore not usable.
- `Resolver.available` additionally calls an optional `Routable(pid, mid)` from `Inputs` so a single unroutable model of a mixed provider is not offered. Default `nil` counts every model as routable.

#### Custom_Provider (2.10, 2.11)

`providers.<id>.endpoint` in config, for an id that no registered provider and no routable catalog entry claims, makes `Factory` return an `openaicompat` provider with that endpoint. The id keeps its config `env` names for credentials. Models come from `providers.<id>.models`, which `catalog.Merge` already adds.

### 3. Credentials (Requirement 3)

`cmd/bellu/keyproviders.go`:

```go
// keyEnv returns, in order: providers.<id>.env from the live config, the
// built-in name (xai, azure), then the catalog `env` list of the provider.
func keyEnv(current func() coreconfig.Config, catalogEnv func(id string) []string) func(id string) []string
```

`catalogEnv` reads `Catalog.Snapshot()[id].Env`. `credential.Store.SetEnv(names, os.Getenv)` already returns the first non-empty variable in list order and lets a stored credential win (3.1 to 3.3). `HasCredentials` already follows `Get`, so 3.4 holds through `Usable`.

For 3.5: `credential.Credential.Metadata["source"] == "env"` is what the provider list API reports. No code path prints the key. The variable *names* may appear in the API, the values may not. A test asserts that the provider list JSON contains no value of a set variable.

### 4. Model info on the request

`provider` gets a plain data type so adapters need no catalog import:

```go
// internal/core/provider/model.go
type SupportType string

const (
	SupportEffort SupportType = "effort"
	SupportToggle SupportType = "toggle"
	SupportBudget SupportType = "budget_tokens"
)

type Support struct {
	Type      SupportType
	Values    []string
	HasValues bool // false: use the protocol default list
	Min, Max  *int
}

// ModelInfo is what an adapter needs to shape a request for one model.
type ModelInfo struct {
	ProviderID     string
	ID             string  // model id without provider prefix
	Package        string  // route package specifier
	Family         string
	ContextLimit   int
	OutputLimit    int
	Reasoning      bool
	Supports       []Support // nil with Reasoning true: protocol default
	ReasoningField string    // catalog `interleaved`
	MaxTokensField string
}

// Request gets one new field.
type Request struct {
	// ... existing fields ...

	// Info describes the model. Nil for requests built outside the agent
	// loop (titles, summaries); adapters then use their own package as the
	// default and treat the model as having protocol-default reasoning.
	Info *ModelInfo
}
```

Effort values:

```go
const (
	EffortNone        Effort = ""        // unchanged: no effort
	EffortOff         Effort = "off"
	EffortNoReasoning Effort = "none"    // alias of off for the OpenAI spelling
	EffortMinimal     Effort = "minimal"
	EffortLow         Effort = "low"
	EffortMedium      Effort = "medium"
	EffortHigh        Effort = "high"
	EffortXHigh       Effort = "xhigh"
	EffortMax         Effort = "max"
)

// ParseEffort accepts exactly off, none, minimal, low, medium, high, xhigh, max.
func ParseEffort(s string) (Effort, bool)

// Rank orders efforts for clamping: off 0, minimal 1, low 2, medium 3, high 4, xhigh 5, max 6.
func (e Effort) Rank() int
```

Wiring in the agent loop (the only changes to `agent/`):

- `agent.ResolvedModel` gets `Info *provider.ModelInfo`. `TurnResolve` fills it from `ModelInfoResolver`, an optional extension of `ModelResolver` like `ImageResolver`. `*modelpick.Resolver` implements it. `rm.Reasoning` stays and is set to `Info.Reasoning`.
- `turn.go` step: `req.Info = t.in.Info` next to `req.Reasoning = StepEffort(...)`.
- `modelpick.Resolver.Info(pid, mid)` converts `catalog.Model` to `provider.ModelInfo` (including `route.Resolve` for `Package`, and `catalog.Support` to `provider.Support`). A model the catalog does not list returns `nil`.
- `modelpick.Resolver.Efforts(pid, mid) []provider.Effort` calls `variant.Efforts`.

`StepEffort`, `RecordEffort`, `SubagentEffort`, `fallbackApplies` and the fallback notice do not change.

### 5. Reasoning_Resolver: `provider/variant` (Requirement 4)

#### Types and entry points

```go
// internal/core/provider/variant/variant.go
package variant

// Variant is one selectable reasoning setting. Settings use the camelCase
// keys of variant.ts; Body holds raw request fields.
type Variant struct {
	ID       string
	Settings map[string]any
	Body     map[string]any
}

type protocol func(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant

// Resolve ports resolve() of variant.ts, including the toggle "none" merge
// and the dedupe by id. supports nil means [{effort}] (Requirement 4.17).
func Resolve(m provider.ModelInfo, supports []provider.Support) []Variant

// protocolFor ports protocolFor(): package override, then
// PROVIDER_API_PROTOCOLS[provider:api], then API_PROTOCOLS[api].
func protocolFor(pkg string) (protocol, bool)

// SupportsOf is the supports list to resolve with: m.Supports, or the
// protocol default when m.Reasoning is true and m.Supports is nil.
func SupportsOf(m provider.ModelInfo) []provider.Support
```

Per-protocol functions keep the `variant.ts` names, in Go case: `openaiChat`, `vertexChat`, `openaiResponses`, `openResponses`, `googleInteractions`, `deepseekChat`, `nvidiaChat`, `workersAIChat`, `basetenChat`, `deepinfraChat`, `openaiCompatible`, `veniceChat`, `moonshotChat`, `alibabaChat`, `zaiChat`, `anthropicMessages`, `minimaxMessages`, `moonshotMessages`, `alibabaMessages`, `zaiMessages`, `gemini`, `openrouter`, `bedrockConverse`, `cohere`, `vercelGateway`, `sapAICore`, `gitlab`. Helpers keep their names too: `efforts`, `toggle`, `thinking`, `thinkingBudget`, `thinkingBody`, `reasoningEffort`, `reasoningEnabled`, `enableThinking`, `chatTemplate`, `templateToggle`, `budgets`, `claudeInfo`, `manualThinking`.

Example of a literal port:

```go
func anthropicMessages(m provider.ModelInfo, s provider.Support, _ []provider.Support) []Variant {
	info := claudeInfo(m)
	opus45 := info.family == "opus" && info.major == 4 && info.minor == 5
	switch s.Type {
	case provider.SupportEffort:
		if info.manual && !opus45 {
			return anthropicMessages(m, provider.Support{Type: provider.SupportBudget, Min: ptr(1024)}, nil)
		}
		var enabled map[string]any
		if opus45 {
			enabled = manualThinking(m)
		} else {
			enabled = map[string]any{"thinking": adaptiveThinking}
		}
		if enabled == nil {
			return nil
		}
		defaults := effortsAbove46(info) // low medium high max (4.6) or + xhigh
		values := filter(valuesOr(s, defaults), func(e string) bool { return !info.always || e != "none" })
		return efforts(values, func(e string) overlay {
			if e == "none" {
				return thinking("disabled")
			}
			return overlay{settings: merge(enabled, map[string]any{"effort": e})}
		})
	case provider.SupportToggle:
		// ...
	case provider.SupportBudget:
		return budgets(m, s, thinkingBudget, anthropicOutputTokenMax)
	}
	return nil
}

var adaptiveThinking = map[string]any{"type": "adaptive", "display": "summarized"}
```

`claudeInfo` uses the same two regular expressions as `variant.ts` (`familyFirst`, `versionFirst`) and `manual := (major==3 && minor==7) || (major==4 && minor<6)`. `always` is true for `fable`, `mythos`, and ids containing `mythos-preview`. `modelID(m)` returns `m.ID`.

#### Selection, clamping and the effort list

```go
// Select picks the variant for an effort.
//  - e is EffortNone ("") or the model has no reasoning: (zero, false).
//  - off / none: the "none" variant when present, else (zero, false)
//    (Requirement 5.8; nothing is sent, as before).
//  - otherwise: the variant whose effort equals e; if the list lacks e, the
//    nearest by Rank, ties toward the lower one (clamp, decision 5.7).
func Select(m provider.ModelInfo, e provider.Effort) (Variant, bool)

// Efforts is the ordered effort list a model accepts. Variant ids map to
// Effort values; "none" is listed as off; "thinking" (toggle) as medium;
// "persistent" is not listed. Empty when the model has no reasoning.
func Efforts(m provider.ModelInfo) []provider.Effort

// DefaultEffort is medium when listed, else the lowest active effort, else
// EffortNone.
func DefaultEffort(list []provider.Effort) provider.Effort
```

`Select` result is cached per `(Package, ID, Supports hash)` in a small `sync.Map`, since `Resolve` runs on every step.

#### Wire translators

Adapters never read `Settings` directly. They call one translator that turns the AI SDK camelCase settings into their wire fields. Each is a port of how the matching protocol file lowers options.

```go
// wire.go

// AnthropicWire: settings.thinking{type,display,budgetTokens} -> thinking{type,display,budget_tokens};
// settings.effort -> output_config.effort; Body merged as is.
func AnthropicWire(v Variant) map[string]any

// BedrockWire returns additionalModelRequestFields: Body["additionalModelRequestFields"],
// plus thinking from Settings when a Claude budget is a typed setting.
func BedrockWire(v Variant) (extra map[string]any, thinkingBudget int)

// GoogleWire: settings.thinkingConfig as is (includeThoughts, thinkingLevel | thinkingBudget).
func GoogleWire(v Variant) map[string]any

// ResponsesWire: settings.reasoningEffort/reasoningSummary/include -> reasoning{effort,summary}, include.
func ResponsesWire(v Variant) map[string]any

// ChatWire: reasoningEffort -> reasoning_effort; thinking{type} -> thinking; enableThinking -> enable_thinking;
// thinkingBudget -> thinking_budget; reasoning{...} as is (OpenRouter); Body merged as is.
func ChatWire(v Variant) map[string]any

// Merge writes opts into body and reports whether any key was written. Moved from provider/reasoning.
func Merge(body, opts map[string]any) bool
```

`InfoFor(req provider.Request, defaultPackage string) provider.ModelInfo` returns `*req.Info` or a synthesized info (package = adapter default, `ID = req.Model`, `OutputLimit = req.MaxOut`, `Reasoning = true`, `Supports = nil`). This keeps adapter tests that build a bare `Request{Reasoning: High}` working.

#### Adapter changes

Every adapter keeps its `markReasoningSent` wrapper and sets `ReasoningSent` exactly when the translator wrote at least one key, as today.

**anthropic** (`anthropic.go`)

```go
func (p *Provider) reasoningOpts(req provider.Request) map[string]any {
	info := variant.InfoFor(req, variant.PkgAnthropic)
	v, ok := variant.Select(info, req.Reasoning)
	if !ok {
		return nil
	}
	return variant.AnthropicWire(v)
}
```

- `maxTokensOf(req)` stays: `req.MaxOut`, else `DefaultMaxTokens`. The main turn now sets `MaxOut`.
- `fitThinking` keeps working on `thinking.type == "enabled"` and fits the budget below `max_tokens` with the 1024 floor (as `fitThinking` in `anthropic-messages.ts`). Adaptive thinking has no budget.
- `body["output_config"]` is merged with a caller `output_config` (the effort key wins).
- Thinking replay (`thinkingOn`) keeps using `isThinkingOn`, which already accepts `adaptive`.

**bedrock** (`bedrock.go`)

- Replace `reasoning.Merge(opts, reasoning.Bedrock(...))` with `variant.Select` over `InfoFor(req, variant.PkgBedrock)` and `BedrockWire`.
- The dead ordering bug goes away: the translator returns `thinking` (adaptive for 4.6+, enabled with budget for budget supports, none for manual Claude effort) and `output_config`. `build` then runs `thinkingFields`, `applyBindingDefault` (Claude 5.1+) and the beta header as it does now.
- `effortFields` and `supportsAdaptive` stay only for a caller-supplied `Options["effort"]`.
- Non-Claude families (Nova 2, `openai.gpt-oss`, `openai.*`, `xai.*`) get fields from `bedrockConverse`, so `ReasoningSent` becomes true for them and the fallback can apply (parity gap 4.4).

**google** (`google.go`)

- `GoogleWire(v)` replaces `reasoning.Google`. `fitThinking` still runs for `thinkingBudget > 0` and leaves `0` and `-1` alone. `thinkingLevel` passes through.
- Toggle models with Effort `off` send `{includeThoughts:false, thinkingBudget:0}`; active efforts send `{includeThoughts:true, thinkingBudget:-1}`.

**openai** (`openai.go`)

- `ResponsesWire(v)` replaces `reasoningpkg.OpenAIResponses`. `none`, `minimal` and `xhigh` pass through. The existing body keeps `include: ["reasoning.encrypted_content"]`.
- `Config.ID` is added (default `"openai"`) for catalog providers that use `@ai-sdk/openai`.

**openaicompat** (`openaicompat.go`)

- `ChatWire(v)` replaces `reasoning.Compat`. The variant for the model comes from `InfoFor(req, "@opencode/ai/providers/openai-compatible")`, so dialects (DeepSeek, Moonshot, Z.ai, Alibaba, OpenRouter, Cohere) apply by `Info.Package` and `Info.ProviderID`.
- The dedicated `openrouter`, `xai`, `azure`, `bellu`, `copilot` and `local` providers keep their constructors. They pass `Info` through unchanged, so the OpenRouter dialect is picked by `Info.Package == ".../openrouter"`.

### 6. Output limit (Requirement 6)

```go
// internal/core/agent/outputlimit.go

const (
	outputTokenFallback = 32_000
	outputTokenMax      = 256_000
	outputTokenMin      = 1_024
	estimateError       = 0.15
	WindowHeadroom      = 0.01
)

// OutputLimitFor ports outputLimit() of model-request.ts.
//   requested = min(output > 0 ? output : 32000, 256000)
//   unknown context or no estimate: requested
//   room      = floor(context*(1-headroom)) - ceil(estimated*(1+0.15))
//   result    = min(requested, max(1024, room))
func OutputLimitFor(contextLimit, outputLimit, estimatedInput int, headroom float64) int
```

Placement: `turn.go`, in the step that builds the request, right after `BuildRequest`:

```go
if req.MaxOut == 0 { // PromptInput.MaxOut is an explicit caller value and wins
	req.MaxOut = OutputLimitFor(t.in.ContextLimit, t.in.OutputLimit, requestTokens(req), WindowHeadroom)
}
```

The estimate uses `requestTokens(req)` (bytes/4), the same estimator the overflow path uses. Bellu has no measured prompt size, so the `measured` term of OpenCode is 0. The existing `MaxOut` values in `titles.go`, `compaction.go` and `summary.go` are untouched (6.10).

Adapters:

| Adapter | Behaviour |
|---|---|
| anthropic | `max_tokens = req.MaxOut` (already). `DefaultMaxTokens` stays for requests with no `MaxOut`. |
| openai | `max_output_tokens` (already). |
| google | `generationConfig.maxOutputTokens` (already). |
| bedrock | `inferenceConfig.maxTokens` (already). Nova 2 at high effort still omits it. |
| openaicompat | `max_tokens`, or `max_completion_tokens` when `Info.MaxTokensField` says so. When the field is unset the adapter writes `max_tokens` (6.7). OpenCode's host-based fallback (`detectMaxTokensField`) is not ported, as 6.7 asks for `max_tokens`. |

```go
// openaicompat.go
field := "max_tokens"
if req.Info != nil && req.Info.MaxTokensField != "" {
	field = req.Info.MaxTokensField
}
if req.MaxOut > 0 {
	body[field] = req.MaxOut
}
```

`catalog.Model.MaxTokensField` is read from the models.dev model `compatibility`-like value when present. models.dev v1 has no such field, so the value is empty for catalog models, and it can be set per model in config `providers.<id>.models.<id>.options.max_tokens_field` (`applyOverride` copies it).

### 7. Effort list API and composer (Requirement 5)

**API.** `ModelEntry` gains one field. The contract (`httpapi/model.go`) and `api/openapi.json` change, and `web/packages/client` is regenerated with `pnpm run clientgen`.

```go
type ModelEntry struct {
	// ... existing fields ...
	Efforts []string `json:"efforts" jsonschema:"Accepted reasoning efforts in menu order; empty when the model has no reasoning control"`
}
```

`modelList` fills it with `modelpick.Resolver.Efforts(pid, mid)` strings. The list is `[]` (not null) for models without reasoning.

**Prompt validation (5.7).** `provider.ParseEffort` accepts the eight values, so the existing check in `promptEffort` still answers 400 for any other string. The message changes to `must be one of off, none, minimal, low, medium, high, xhigh, max` and `prompt_effort_test.go` is updated. A known value that the model's list lacks is accepted and stored. `variant.Select` clamps it when the request is built. This choice is stated here because Requirement 5.7 reads as "reject": the design keeps the validation at the string level only.

**Composer** (`composer/logic/picks.ts`, `composer/options.tsx`):

```ts
export const ALL_EFFORTS = ["off", "none", "minimal", "low", "medium", "high", "xhigh", "max"] as const;
export type Effort = (typeof ALL_EFFORTS)[number];

/** Efforts of a model: its `efforts` list, else [] (hidden control). */
export const effortsOf = (m: ModelEntry | undefined): Effort[] => (m?.efforts ?? []).filter(isEffort);

/** The saved effort when it is in the list, else the list default (medium, else the first active one). */
export function effortFor(list: readonly Effort[], saved: string | null): Effort;
```

- `reasoningCapable()` becomes `effortsOf(selected()).length > 0` (5.6). The `EffortPicker` is already wrapped in `<Show when={options.reasoningCapable()}>`.
- `EffortPicker` iterates `effortsOf(selected())` instead of the fixed `EFFORTS` (5.4). Labels: `off` Off, `minimal` Minimal, `low` Low, `medium` Medium, `high` High, `xhigh` Extra high, `max` Max. A list that is exactly `[off, medium]` shows "Off" and "On".
- The `effort` memo uses `effortFor(list, loadEffort(modelKey))`, so a model change resets a stored value that the new list lacks (5.5). The stored value is not overwritten until the user picks.
- `composer.tsx` sends `reasoning_effort: options.effort()` as it does today.

### 8. Reasoning replay and request rules in `openaicompat` (Requirements 7, 8)

Ported from `openai-chat.ts`. New files keep `openaicompat.go` readable.

```go
// replay.go

// reasoningDelta ports reasoningDelta(): the configured field first, then
// reasoning_content, reasoning, reasoning_text.
func reasoningDelta(d chunkDelta, configured string) (field, text string)

// detail is one reasoning_details entry. Unknown shapes are dropped.
type detail struct{ raw map[string]any }

// appendDetails merges streamed details (by index for summary entries).
func appendDetails(dst []detail, src []detail) []detail

// lowerReasoning ports lowerAssistantMessage's reasoning part: it returns
// the extra wire fields for one assistant message.
func lowerReasoning(blocks []provider.Block, info *provider.ModelInfo, requireReasoning bool) map[string]any
```

Stream side (7.1, 7.4): the chunk decoder reads `reasoning_content`, `reasoning`, `reasoning_text` and `reasoning_details`. Text from the first three yields `provider.ReasoningDelta`. `reasoning_details` entries are stored on the stream state and, at the end of a reasoning block, yielded as `provider.ReasoningEnd{Signature: <JSON of details>}`. The agent already stores `ReasoningEnd.Signature` on the reasoning part and rebuilds `Block{Kind: BlockThinking, Signature}` for replay (`request.go` `case session.PartReasoning`). The detail JSON therefore travels through the store unchanged, with no schema change.

Request side (7.2, 7.3, 7.5): for each assistant message with a `BlockThinking` block:

1. `field := info.ReasoningField` (the catalog `interleaved` value). If empty, the observed field name stored with the block is used; if none was observed and `requireReasoning` is false, no scalar field is written (7.3).
2. `requireReasoning` follows OpenCode: true when `ReasoningField != ""`, or the provider id or base URL or model id contains `deepseek`. It writes an empty `reasoning_content` on assistant messages that have no reasoning.
3. The scalar field carries the concatenated reasoning text. `reasoning_details` is replayed unchanged when the stored `Signature` decodes to a details list. Kimi entries lose `index`, as in `lowerReasoningDetail`. OpenRouter entries keep every field (7.4).
4. When `req.Reasoning == EffortNone` (the fallback turned reasoning off, or the model is not capable) no reasoning field is written at all (7.5).

```go
// toolid.go

// idNormalizer returns a request-scoped, injective rewrite of tool call ids
// for the model family. Original ids that already match the family pattern
// are reserved first, so a rewritten id never collides with one of them.
func idNormalizer(family idFamily, ids []string) func(string) string

type idFamily int

const (
	idFamilyNone idFamily = iota
	idFamilyMistral // ^[A-Za-z0-9]{9}$ (hash of the id, retry with ":n" on collision)
	idFamilyClaude  // [A-Za-z0-9_-] only: other characters become "_"
	idFamilyOpenAI  // at most 40 characters
)

// familyOf: Mistral when the model id contains mistral, devstral, codestral,
// pixtral or mixtral; Claude when it contains "claude"; OpenAI when the
// provider is openai or azure or the model id starts with "openai/".
func familyOf(providerID, modelID string) idFamily
```

The normalizer is built once per request from every tool call id in `req.Messages` and applied to both the assistant `tool_calls[].id` and the matching `tool_call_id` (8.4). Collisions get a deterministic suffix, truncated to the family length (8.5).

Mistral message rules (8.6, 8.7), applied after the messages are lowered:

```go
// mistralRules inserts an assistant "Done." message between a tool result and
// a following user message, and merges adjacent user messages with "\n".
func mistralRules(msgs []wireMessage) []wireMessage
```

The Mistral switch is on when the model id matches the family list or `Config.Mistral` is set (`mistral-chat` route).

### 9. Gemini schema normalizer (Requirement 9)

```go
// internal/core/provider/google/schema.go

// NormalizeSchema ports GeminiJsonSchema.normalize. It rewrites:
//   - required entries with no matching property are removed
//   - draft-04 boolean exclusiveMinimum/exclusiveMaximum become numeric
//   - tuple "items" becomes "prefixItems"; "additionalItems" becomes "items"
//   - a recursive $ref that does not pass through an optional property or a
//     possibly empty array is replaced by {}
// Values under const, default, enum, examples and dependentRequired are
// never rewritten. Everything else is returned unchanged.
func NormalizeSchema(s map[string]any) map[string]any
```

Helpers keep the OpenCode names: `normalizeNode`, `cutLoops`, `schemaMaps`, `valueKeys`. `google.go` calls `NormalizeSchema(t.Schema)` where it writes `parametersJsonSchema`/`parameters` for each tool (`google.go:304-308`). Output is a new map. The input is not modified.

### 10. Timeline (Requirement 10)

`categoryOf` in `web/packages/app/src/session/logic/rows.ts` gets one case. `Category` is extended with `"finish"` and `TimelineDetail` is not changed (the new category has no placement setting). Hiding goes through a small rule in `toRows`:

```ts
case "finish":
  return rec(part.data).reason === "tool_calls" ? "hidden-finish" : undefined;
```

`toRows` skips a part whose category is `hidden-finish` before the placement logic and does not call `flush()`, so a run of tool parts continues across it (10.1, 10.2). A finish part with any other reason has category `undefined`, as today, and renders as a separate row (10.3). `forcedVisible` is not consulted for `hidden-finish`.

## Data Models

### Catalog JSON (bundled snapshot, wire layout)

New optional fields only. A model entry may now contain:

```json
{
  "name": "Claude Sonnet 4.6",
  "family": "claude-sonnet",
  "status": "beta",
  "route": { "npm": "@ai-sdk/anthropic", "api": "https://api.anthropic.com/v1", "shape": "" },
  "supports": [ { "type": "effort", "values": ["low", "medium", "high"], "has_values": true } ],
  "reasoning_field": "",
  "limit": { "context": 1000000, "input": 0, "output": 64000 }
}
```

A provider entry may contain `"npm"`, `"api"` and `"env": ["ANTHROPIC_API_KEY"]`. Existing files without these fields parse as before.

### `GET /api/model`

```json
{ "data": [ { "provider_id": "anthropic", "model_id": "claude-sonnet-4-6", "reasoning": true,
              "efforts": ["off", "low", "medium", "high", "max"] } ] }
```

### Effort order

`off < minimal < low < medium < high < xhigh < max`. `none` is an input alias of `off` and never appears in `efforts`.

## Error Handling

| Situation | Behaviour |
|---|---|
| models.dev field missing or malformed | Zero value, entry kept (1.7). A model that does not decode is skipped. |
| Package not routable | `Usable` false. A direct request returns `KindUnknownModel` with message "provider package not supported". |
| No credential | Provider not usable (3.4). |
| Effort not in the model list | Clamped to the nearest listed effort (ties lower). `off` with no disable variant sends nothing. |
| Invalid effort string | 400 `body.reasoning_effort` (existing path, new message). |
| Provider rejects reasoning options | Unchanged: `KindInvalidRequest` with `ReasoningSent` leads to one redo without reasoning and the notice (11.1). `ReasoningSent` is set whenever a translator wrote a key, which now also covers non-Claude Bedrock models. |
| `Request.Info` nil | Adapter default package, protocol-default effort list. |
| Room below 1024 | Raised to 1024, or the catalog output limit when lower (6.5). The provider may reject it; the existing overflow path handles that. |
| Reasoning details of unknown shape | Dropped at the stream boundary, as in OpenCode. |
| Schema normalizer receives non-map | Returns `{}` (as `normalize` does). |
| Catalog fetch fails | Bundled snapshot stays current (11.4, existing behaviour). |

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

**Reflection on overlapping criteria**

The prework found these overlaps, merged below:

- 1.1 to 1.4 (stored fields and effective value) become one catalog parse property. 1.5 and 1.6 become one status property.
- 2.6, 3.4 and 2.8 all say "usable iff routable and credentialed", so one property covers them.
- 4.2, 4.7, 4.10, 4.12, 4.13 and 4.16 all say "the wire value equals the selected effort for every effort in the list". They stay separate only where the wire shape differs (Anthropic, Bedrock, Gemini, Responses, Chat), because each tests a different translator.
- 4.18 and 5.8 are special cases of the `Select` contract, so they join it.
- 5.3 (list derived from options) and 4.17 (defaults) join as one list property.
- 8.4 is implied by 8.5 plus determinism, but both stay: determinism is about call and result agreeing, 8.5 is about distinct ids.
- 9.5 (valid schema unchanged) is implied by idempotence only for normalized outputs, so it stays.
- 10.1 and 10.3 combine into one visibility property.

### Property 1: Catalog parsing keeps routing and reasoning metadata

For any generated models.dev payload, parsing yields, for every non-deprecated chat model, the provider's `npm`, `api` and `env`, the model's `family`, `status`, `interleaved` field and reasoning supports (equal to the `v1.ts` conversion), and an effective package, base URL and shape in which each model-level override replaces the provider value.

**Validates: Requirements 1.1, 1.2, 1.3, 1.4**

### Property 2: Deprecated models are excluded, alpha and beta models are kept

For any generated models.dev payload, no model with status `deprecated` appears in the parsed models, and every otherwise valid model with status `alpha` or `beta` does.

**Validates: Requirements 1.5, 1.6**

### Property 3: Parsing tolerates missing fields and both layouts agree

For any generated payload from which random optional fields are removed, parsing succeeds while one valid model remains, absent fields hold their zero value, and the other models are unchanged. For any `Model`, encoding it in the bundled wire layout and parsing it back yields an equal `Model`.

**Validates: Requirements 1.7, 1.8**

### Property 4: Usability follows routability and credentials

For any catalog provider, any model package and any credential store, a provider is usable if and only if its package is routable and a credential exists (configured key, or a non-empty variable from its `env` list). A package outside the routing table is never usable.

**Validates: Requirements 2.6, 2.8, 3.4**

### Property 5: Catalog base URL is where requests go

For any HTTP base URL (with or without trailing slash), a request through the openaicompat adapter created by the route for a chat-completions model reaches `<base>/chat/completions`.

**Validates: Requirements 2.7**

### Property 6: Environment credential order

For any `env` name list and any environment map, with no stored credential the credential is the first non-empty variable in list order, and when a stored credential exists it is used regardless of the environment.

**Validates: Requirements 3.1, 3.2, 3.3**

### Property 7: Selection stays within the model's effort list

For any model, any supports list and any effort, `Select` either returns no variant, or returns a variant whose id is in the model's list. For a model without reasoning it always returns none. For `off` or `none` it returns the `none` variant exactly when the list has one. For an effort in the list it returns that effort's variant, and for an effort not in the list it returns the nearest listed effort by rank, preferring the lower one.

**Validates: Requirements 4.18, 5.7, 5.8**

### Property 8: Effort list derives from options and protocol defaults

For any generated supports list (with or without values, toggle, budget) and any package, `Efforts` equals the ordered ids of `Resolve` with `none` shown as `off`, and a reasoning model with no stated supports gets the protocol default list.

**Validates: Requirements 4.17, 5.3**

### Property 9: Effort parsing accepts exactly the defined values

For any string, `ParseEffort` succeeds if and only if the string is one of `off`, `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`.

**Validates: Requirements 5.1**

### Property 10: Anthropic adaptive thinking for Claude 4.6 and later

For any Claude model id at version 4.6 or later and any effort in its list other than `none`, the Anthropic wire body has `thinking` of type `adaptive` with display `summarized` and `output_config.effort` equal to the effort.

**Validates: Requirements 4.2**

### Property 11: Manual Claude budgets stay under the ceiling

For any Claude id at 3.7 or 4.0 to 4.5 (not Opus 4.5), any output limit and any minimum, the resolved budget variants are `high` and `max` with a `budget_tokens` value of at most 31999 and at most the output limit minus one, and `high` is at most `max`. For Opus 4.5 the budget is `min(16000, output-1)` and no thinking is sent when that is under 1024.

**Validates: Requirements 4.3, 4.4**

### Property 12: Bedrock Claude fields follow the model version

For any Bedrock Claude id at 4.6 or later and any effort in its list, `additionalModelRequestFields` has adaptive `thinking` and `output_config.effort` equal to the effort. For any manual-version Claude id with effort support it has `output_config.effort` and no `thinking`.

**Validates: Requirements 4.7, 4.8**

### Property 13: Effort reaches the wire for effort-style protocols

For any model and any effort in its list: the Gemini wire has `includeThoughts: true` and `thinkingLevel` equal to the effort (effort models); the Responses wire has `reasoning.effort` equal to the effort with summary `auto` and the encrypted-content include; the Chat wire (OpenAI, Mistral and unknown OpenAI-compatible hosts) has `reasoning_effort` equal to the effort.

**Validates: Requirements 4.10, 4.12, 4.13, 4.16**

### Property 14: Variant tables match OpenCode

For every model in the golden table (Claude 3.7, 4.5, Opus 4.5, 4.6; Gemini 2.5 and 3; a GPT-5 class model; DeepSeek; one OpenAI-compatible host; Bedrock Nova 2, gpt-oss, `openai.*`, `xai.*`; OpenRouter in each support type; Moonshot, Z.ai, Alibaba, MiniMax, Cohere), `Resolve` returns the same ids, settings and body as `variant.ts` produced for the same input.

**Validates: Requirements 4.5, 4.6, 4.9, 4.11, 4.14, 4.15, 12.2, 12.3**

### Property 15: Reasoning-off retry stays possible

For any request that carries an effort and for which an adapter wrote at least one reasoning key, every error the adapter yields has `ReasoningSent` set. For any request where no key was written, `ReasoningSent` is not set.

**Validates: Requirements 11.1**

### Property 16: Output limit is bounded and fitted

For any context limit, output limit, estimated input and headroom, `OutputLimitFor` is at least 1024 (or the requested limit when that is lower), at most 256000, at most the requested limit (the catalog output, or 32000 when it is zero), and equal to the requested limit when the room left in the context window exceeds it.

**Validates: Requirements 6.2, 6.3, 6.4, 6.5**

### Property 17: Output limit is written to the declared field

For any output limit and any `MaxTokensField` in `{"", "max_tokens", "max_completion_tokens"}`, the openaicompat body has the limit under the declared field (under `max_tokens` when unset) and under no other token-limit field. For any limit and effort, the Anthropic body's `max_tokens` equals the limit and any thinking budget is below it and at least 1024.

**Validates: Requirements 6.6, 6.7, 6.8**

### Property 18: Reasoning is read from every accepted field

For any streamed chunk that carries reasoning text in `reasoning_content`, `reasoning`, `reasoning_text` or `reasoning_details`, the adapter yields that text as reasoning deltas, in order.

**Validates: Requirements 7.1**

### Property 19: Reasoning replay follows the declared field

For any assistant history with reasoning blocks and any declared field name, the next request carries the concatenated reasoning text under that field on exactly those assistant messages. With no declared field and no required-reasoning rule it carries none. With no reasoning effort on the request it carries none.

**Validates: Requirements 7.2, 7.3, 7.5**

### Property 20: Reasoning details round trip

For any list of known reasoning-details entries streamed by the provider, storing them and building the next request yields the same entries unchanged (Kimi entries without `index`).

**Validates: Requirements 7.4**

### Property 21: Tool call ids match the family pattern

For any original tool call id (any characters, any length), the rewritten id has exactly 9 alphanumeric characters for Mistral, only `A-Za-z0-9_-` for Claude, and at most 40 characters for OpenAI.

**Validates: Requirements 8.1, 8.2, 8.3**

### Property 22: Tool call id rewriting is consistent and injective

For any history, the assistant tool call and its matching tool result get the same rewritten id, and distinct original ids in one request get distinct rewritten ids.

**Validates: Requirements 8.4, 8.5**

### Property 23: Mistral message order

For any history lowered for a Mistral model, no tool message is directly followed by a user message and no two user messages are adjacent.

**Validates: Requirements 8.6, 8.7**

### Property 24: Normalized Gemini schemas are valid

For any generated JSON schema, the normalized output has no `required` entry without a matching property, no array-valued `items`, no boolean `exclusiveMinimum` or `exclusiveMaximum`, and no recursive `$ref` that is not guarded by an optional property or a possibly empty array.

**Validates: Requirements 9.1, 9.2, 9.3**

### Property 25: Schema normalization is idempotent and keeps valid schemas

For any schema, `NormalizeSchema(NormalizeSchema(s))` equals `NormalizeSchema(s)`. For any schema that is already valid for Generate Content, `NormalizeSchema(s)` equals `s`. For the shared test schemas the output equals the output of `gemini-json-schema.ts`.

**Validates: Requirements 9.4, 9.5, 9.6**

### Property 26: Tool-call finish rows are hidden and do not split groups

For any list of parts, `toRows` contains no row for a `finish` part with reason `tool_calls`, a `finish` part with any other reason still has its row, and any run of two or more tool parts separated only by `finish` parts with reason `tool_calls` forms one group row.

**Validates: Requirements 10.1, 10.2, 10.3, 12.6**

## Testing Strategy

### Approach

Both kinds of test are used. Property tests cover the pure logic (parsing, resolution, clamping, limits, id rewriting, schema normalization, row building). Example tests and golden tests cover the fixed tables and wiring. Property tests run at least 100 iterations (`rapid.Check` default is 100). Each test names its property:

```go
// Feature: adaptive-model-layer, Property 7: Selection stays within the model's effort list
func TestSelectWithinList(t *testing.T) { rapid.Check(t, func(t *rapid.T) { /* ... */ }) }
```

Go tests use `pgregory.net/rapid` (already in `go.mod`, used by `provider/streamprop`). Web tests use `fast-check` (already used by `rows-*.property.test.ts`).

### Golden tests against OpenCode (Requirements 12.1 to 12.3)

`tools/variantgolden/gen.ts` runs under `bun` in `opencode-ref/packages/core`. It imports `Variant.resolve` and `GeminiJsonSchema.normalize` and writes:

- `internal/core/provider/variant/testdata/opencode_variants.json`: for each model in a fixed table (id, package, output limit, supports) the list of `{id, settings, body}`.
- `internal/core/provider/google/testdata/opencode_schema.json`: input and output of each shared test schema.

The files are checked in. `go test` reads them and needs no network and no bun. `go test -update-golden` is not used for these two files. They change only when someone re-runs the generator against a newer OpenCode checkout, and the commit message names that checkout.

Per-protocol request-body goldens (`testdata/golden_body_*.json`, as in `anthropic/golden_body_test.go`) are added for: Anthropic Messages (Claude 3.7, 4.5, Opus 4.5, 4.6), Bedrock Converse (Claude 4.6, Nova 2), Gemini (2.5 toggle, 3 effort), OpenAI Responses (GPT-5 class), OpenAI Chat (DeepSeek, one compatible host). Each takes a fixed `Request` with `Info` and an effort and compares the full JSON body.

### Property test generators

- `catalog`: a `rapid` generator for models.dev payloads (providers with `npm`, `api`, `env`; models with `reasoning_options`, `interleaved` as bool, string or object, `provider` overrides, all statuses, random field removal).
- `variant`: generator for `Support` lists, Claude id strings (`claude-<family>-<major>[-<minor>]`, with and without `anthropic.` and date suffixes), output limits 0 to 300000.
- `openaicompat`: extend `streamprop` with reasoning-field chunks and a history generator with tool calls whose ids are arbitrary strings (including empty, 200 characters, and ids that collide after cleaning).
- `google`: recursive schema generator with `required`, tuple `items`, boolean exclusive bounds and self-referencing `$ref`.
- `web`: `fast-check` arbitraries already exist in `rows-order.property.test.ts`. Add `finish` parts with reasons `tool_calls`, `stop`, `length`.

### Example and integration tests

- Registry: each row of the Protocol_Registry table returns the expected adapter. The dedicated providers win over the fallback. `watsonx`, SAP, GitLab and Venice are not usable (2.1 to 2.5, 2.9, 2.12).
- Custom_Provider with an `endpoint` serves a request through `httptest` (2.10, 2.11).
- `GET /api/model` returns `efforts` for a reasoning model and `[]` for a plain one (5.2). `GET /api/provider` never contains the value of a set key variable (3.5).
- Agent: a fake provider sees `Request.MaxOut` equal to `OutputLimitFor(...)` on a main step, and the original values on title and compaction requests (6.1, 6.10).
- Reasoning fallback: the existing `turn_test.go` cases keep passing without edits (11.1).
- Composer (Solid test, as in `composer-effort.test.tsx`): list shown equals `efforts` of the selected model, a model switch resets an effort the new list lacks, and a model with an empty list hides the control (5.4 to 5.6).
- `provider.Registry.SetFallback`: a registered id wins over the fallback.

### Existing tests that change

| Test | Change |
|---|---|
| `provider/reasoning/*_test.go` | Move to `provider/variant`. The package `reasoning` is deleted. |
| `httpapi/prompt_effort_test.go` | The 400 message text lists eight values. |
| `anthropic/reasoning_test.go`, `openai`, `google`, `bedrock`, `openaicompat/reasoning_test.go` | Expected bodies for Claude 4.6+ become adaptive. Other expectations are unchanged. |
| `web composer-effort.test.tsx` | Uses `efforts` from the model entry. |
| `web rows.test.ts` | `categoryOf(finish)` stays `undefined` for non-`tool_calls` reasons. |

### Verification commands

`go build ./...`, `go vet ./...`, `go test ./internal/core/...`, and from `web`: `pnpm run clientgen`, then `pnpm vitest --run` for the touched files (12.4 to 12.6). The manual smoke test of Requirement 12.7 is documented in `docs/opencode-parity.md` under "Verification".

## Out of Scope

- `internal/core/agent/prompts/build.txt` and model-family prompt variants.
- Tool-result images, empty-response continuation, catalog disk cache, per-turn effort system messages, cost tiers, Google cache-read tokens, Bedrock cache TTL, OpenRouter headers, quota error split (audit gap 12 and parts of gap 11).
- Azure, xAI and Copilot moving to the Responses API.
- Interactions and Cohere-chat protocols, Vertex, Cloudflare gateways, Vercel gateway.
