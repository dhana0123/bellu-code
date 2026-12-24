// Generates golden fixtures from OpenCode's own variant resolver and Gemini schema normalizer.
//
// Run under bun in the OpenCode checkout:
//   cd opencode-ref/packages/core
//   bun /abs/path/to/bellu-code-next/tools/variantgolden/gen.ts [/abs/path/to/bellu-code-next]
//
// OPENCODE_REF (default: three levels above cwd, i.e. the checkout root) selects the checkout whose
// sources are imported. Commit messages for regenerated files must name the OpenCode commit.
import { mkdirSync, writeFileSync } from "node:fs"
import { dirname, join, resolve } from "node:path"

const ref = resolve(process.env.OPENCODE_REF ?? join(process.cwd(), "..", ".."))
const out = resolve(process.argv[2] ?? join(import.meta.dir, "..", ".."))

const { Model } = await import(join(ref, "packages/core/src/model.ts"))
const { Provider } = await import(join(ref, "packages/core/src/provider.ts"))
const { Variant } = await import(join(ref, "packages/core/src/variant.ts"))
const { GeminiJsonSchema } = await import(join(ref, "packages/ai/src/protocols/utils/gemini-json-schema.ts"))

type Support =
  | { type: "effort"; values?: string[] }
  | { type: "toggle" }
  | { type: "budget_tokens"; min?: number; max?: number }

type Entry = {
  name: string
  package: string
  provider: string
  model: string
  output: number
  supports: Support[]
}

const P = "@opencode/ai/providers/"
const effort = (...values: string[]): Support => ({ type: "effort", values })
const E3 = effort("low", "medium", "high")
const toggle: Support = { type: "toggle" }
const budget = (min?: number, max?: number): Support => ({ type: "budget_tokens", ...(min !== undefined ? { min } : {}), ...(max !== undefined ? { max } : {}) })

const TABLE: Entry[] = [
  // Anthropic Messages
  { name: "claude-3.7", package: P + "anthropic", provider: "anthropic", model: "claude-3-7-sonnet-20250219", output: 64000, supports: [budget(1024)] },
  { name: "claude-4.5", package: P + "anthropic", provider: "anthropic", model: "claude-sonnet-4-5", output: 64000, supports: [budget(1024)] },
  { name: "claude-opus-4.5", package: P + "anthropic", provider: "anthropic", model: "claude-opus-4-5", output: 64000, supports: [effort("low", "medium", "high"), budget(1024)] },
  { name: "claude-4.6", package: P + "anthropic", provider: "anthropic", model: "claude-opus-4-6", output: 128000, supports: [effort("low", "medium", "high", "max")] },
  { name: "claude-4.6-small-output", package: P + "anthropic", provider: "anthropic", model: "claude-sonnet-4-6", output: 1000, supports: [effort("low", "high")] },
  // Bedrock Converse
  { name: "bedrock-claude-4.6", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "anthropic.claude-opus-4-6-v1", output: 128000, supports: [effort("low", "medium", "high", "max")] },
  { name: "bedrock-claude-4.5", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "anthropic.claude-sonnet-4-5-20250929-v1:0", output: 64000, supports: [budget(1024)] },
  { name: "bedrock-nova-2", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "amazon.nova-2-lite-v1:0", output: 64000, supports: [effort("low", "medium", "high")] },
  { name: "bedrock-gpt-oss", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "openai.gpt-oss-120b-1:0", output: 32000, supports: [E3] },
  { name: "bedrock-openai", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "openai.gpt-5-mini-v1:0", output: 32000, supports: [E3] },
  { name: "bedrock-xai", package: P + "amazon-bedrock", provider: "amazon-bedrock", model: "xai.grok-4-v1:0", output: 32000, supports: [E3] },
  // Google Generate Content
  { name: "gemini-2.5-toggle", package: P + "google", provider: "google", model: "gemini-2.5-flash", output: 65536, supports: [toggle] },
  { name: "gemini-2.5-budget", package: P + "google", provider: "google", model: "gemini-2.5-pro", output: 65536, supports: [budget(128, 32768)] },
  { name: "gemini-3-effort", package: P + "google", provider: "google", model: "gemini-3-pro-preview", output: 65536, supports: [effort("low", "high")] },
  // OpenAI Responses, GPT-5 class
  { name: "gpt-5-responses", package: P + "openai", provider: "openai", model: "gpt-5", output: 128000, supports: [effort("minimal", "low", "medium", "high")] },
  { name: "gpt-5-codex-responses", package: P + "openai/responses", provider: "openai", model: "gpt-5-codex", output: 128000, supports: [effort("low", "medium", "high")] },
  // OpenAI Chat Completions
  { name: "deepseek", package: P + "deepseek", provider: "deepseek", model: "deepseek-reasoner", output: 64000, supports: [toggle, effort("high", "max")] },
  { name: "openai-compatible-effort", package: P + "openai-compatible", provider: "acme", model: "acme-reasoner-1", output: 32000, supports: [E3] },
  { name: "openai-compatible-toggle", package: P + "openai-compatible", provider: "acme", model: "acme-reasoner-1", output: 32000, supports: [toggle] },
  // OpenRouter
  { name: "openrouter-effort", package: P + "openrouter", provider: "openrouter", model: "openai/gpt-5", output: 128000, supports: [E3] },
  { name: "openrouter-toggle", package: P + "openrouter", provider: "openrouter", model: "z-ai/glm-4.6", output: 64000, supports: [toggle] },
  { name: "openrouter-budget", package: P + "openrouter", provider: "openrouter", model: "anthropic/claude-sonnet-4.5", output: 64000, supports: [budget(1024)] },
  // Others
  { name: "moonshot-chat", package: P + "moonshot/chat", provider: "moonshotai", model: "kimi-k2-thinking", output: 32000, supports: [toggle] },
  { name: "moonshot-messages", package: P + "moonshot/messages", provider: "moonshotai", model: "k3", output: 32000, supports: [toggle, effort("low", "high", "max")] },
  { name: "zai-chat", package: P + "zai/chat", provider: "zai", model: "glm-4.6", output: 98304, supports: [toggle] },
  { name: "zai-coding-plan-messages", package: P + "zai-coding-plan/messages", provider: "zai-coding-plan", model: "glm-4.6", output: 98304, supports: [toggle] },
  { name: "alibaba-chat", package: P + "alibaba/chat", provider: "alibaba", model: "qwen3-max", output: 65536, supports: [toggle, budget(1024)] },
  { name: "alibaba-messages", package: P + "alibaba/messages", provider: "alibaba", model: "qwen3-coder-plus", output: 65536, supports: [toggle, budget(1024)] },
  { name: "minimax-messages", package: P + "minimax/messages", provider: "minimax", model: "MiniMax-M3", output: 64000, supports: [toggle] },
  { name: "cohere", package: P + "cohere", provider: "cohere", model: "command-a-reasoning-08-2025", output: 32000, supports: [toggle, budget(1000, 32000)] },
]

const models = TABLE.map((entry) => {
  const info = Model.Info.default(Provider.ID.make(entry.provider), Model.ID.make(entry.model)) as any
  info.package = entry.package
  info.modelID = Model.ID.make(entry.model)
  info.limit = { ...info.limit, output: entry.output }
  const variants = Variant.resolve(Model.Info.make(info), entry.supports).map((v: any) => ({
    id: String(v.id),
    ...(v.settings !== undefined ? { settings: v.settings } : {}),
    ...(v.body !== undefined ? { body: v.body } : {}),
  }))
  return {
    name: entry.name,
    input: {
      package: entry.package,
      providerID: entry.provider,
      modelID: entry.model,
      limit: { output: entry.output },
      supports: entry.supports,
    },
    variants,
  }
})

const SCHEMAS: { name: string; schema: unknown }[] = [
  {
    name: "dangling-required",
    schema: { type: "object", properties: { a: { type: "string" } }, required: ["a", "missing"] },
  },
  {
    name: "tuple-items",
    schema: { type: "array", items: [{ type: "string" }, { type: "integer" }] },
  },
  {
    name: "recursive-ref",
    schema: {
      $ref: "#/$defs/node",
      $defs: {
        node: {
          type: "object",
          properties: { value: { type: "string" }, children: { type: "array", items: { $ref: "#/$defs/node" } } },
          required: ["value"],
        },
      },
    },
  },
  {
    name: "boolean-exclusive-bounds",
    schema: {
      type: "object",
      properties: {
        n: { type: "number", minimum: 0, exclusiveMinimum: true, maximum: 10, exclusiveMaximum: true },
        m: { type: "number", minimum: 1, exclusiveMinimum: false },
      },
    },
  },
  {
    name: "already-valid",
    schema: {
      type: "object",
      properties: { name: { type: "string", description: "n" }, tags: { type: "array", items: { type: "string" } } },
      required: ["name"],
    },
  },
]

const schemas = SCHEMAS.map((item) => ({
  name: item.name,
  input: item.schema,
  output: GeminiJsonSchema.normalize(structuredClone(item.schema)),
}))

const write = (rel: string, value: unknown) => {
  const file = join(out, rel)
  mkdirSync(dirname(file), { recursive: true })
  writeFileSync(file, JSON.stringify(value, null, 2) + "\n")
  console.log("wrote", file)
}
write("internal/core/provider/variant/testdata/opencode_variants.json", { models })
write("internal/core/provider/google/testdata/opencode_schema.json", { schemas })
