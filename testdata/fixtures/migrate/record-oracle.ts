// Records the oracle for Property 46 (internal/core/migrate/oracle_property_test.go).
//
// Run once, outside this repository's build, with the reference checkout given
// by the REFERENCE_REPO environment variable:
//
//	REFERENCE_REPO=<checkout> bun testdata/fixtures/migrate/record-oracle.ts
//
// It generates legacy configs from a fixed seed, loads each through the
// reference loader's normalizer, and writes into ./corpus:
//
//	case-NNN.jsonc          the legacy config (no $schema; the test adds one)
//	case-NNN.oracle.json    the effective settings the reference loader gives
//
// The outputs are committed as data; the test never runs this script.
import { mkdirSync, writeFileSync, readdirSync, rmSync } from "node:fs"
import { join, dirname } from "node:path"
import { fileURLToPath } from "node:url"

const ref = process.env.REFERENCE_REPO
if (!ref) throw new Error("set REFERENCE_REPO to the reference checkout")
const { ConfigNormalize } = await import(join(ref, "packages/core/src/config/normalize.ts"))

const out = join(dirname(fileURLToPath(import.meta.url)), "corpus")
mkdirSync(out, { recursive: true })
for (const f of readdirSync(out)) if (f.startsWith("case-")) rmSync(join(out, f))

// mulberry32, so reruns give the same corpus.
let seed = 0x5eed46
const rnd = () => {
  seed = (seed + 0x6d2b79f5) | 0
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296
}
const int = (n: number) => Math.floor(rnd() * n)
const pick = <T>(xs: readonly T[]): T => xs[int(xs.length)]
const maybe = (p = 0.5) => rnd() < p
const words = ["alpha", "beta", "gamma", "delta", "omega", "sigma", "kappa", "zeta"]
const word = () => pick(words) + int(100)
const modelId = () => `${pick(["anthropic", "openai", "google", "mistral"])}/${pick(["m", "claude-x", "gpt-y", "flash"])}${int(9)}`
const actions = ["allow", "ask", "deny"] as const

function agent() {
  const a: Record<string, unknown> = {}
  if (maybe()) a.model = modelId()
  if (maybe()) a.prompt = `prompt ${word()}`
  if (maybe()) a.description = `desc ${word()}`
  if (maybe()) a.mode = pick(["subagent", "primary", "all"])
  if (maybe(0.3)) a.hidden = maybe()
  if (maybe(0.3)) a.color = "#" + [0, 0, 0].map(() => (int(256) | 0x100).toString(16).slice(1)).join("")
  if (maybe(0.4)) (maybe() ? (a.steps = 1 + int(50)) : (a.maxSteps = 1 + int(50)))
  if (maybe(0.3)) a.disable = maybe()
  return a
}

function permission() {
  const p: Record<string, unknown> = {}
  for (const tool of ["*", "bash", "edit", "read"]) {
    if (!maybe(0.5)) continue
    if (maybe()) p[tool] = pick(actions)
    else {
      const rules: Record<string, string> = {}
      for (let i = 0; i < 1 + int(3); i++) rules[pick(["git *", "rm *", "*", "src/**", "*.md"]) + (maybe() ? "" : int(5))] = pick(actions)
      p[tool] = rules
    }
  }
  return p
}

function legacyConfig() {
  const c: Record<string, unknown> = {}
  if (maybe()) c.model = modelId()
  if (maybe(0.4)) c.small_model = modelId()
  if (maybe(0.3)) c.default_agent = pick(["build", "plan", word()])
  if (maybe(0.4)) c.username = word()
  if (maybe(0.3)) c.shell = pick(["/bin/zsh", "/bin/bash", "fish"])
  if (maybe(0.4)) c.autoupdate = pick([true, false, "notify"])
  if (maybe(0.4)) c.instructions = Array.from({ length: 1 + int(3) }, () => `docs/${word()}.md`)
  if (maybe(0.6)) {
    c.agent = {}
    for (let i = 0; i < 1 + int(3); i++) (c.agent as any)[pick(["build", "plan", "review", "docs"]) + i] = agent()
  }
  if (maybe(0.5)) {
    c.command = {}
    for (let i = 0; i < 1 + int(3); i++) {
      const cmd: Record<string, unknown> = { template: `do ${word()}` }
      if (maybe()) cmd.description = `d ${word()}`
      if (maybe(0.3)) cmd.agent = word()
      if (maybe(0.3)) cmd.model = modelId()
      if (maybe(0.3)) cmd.subtask = maybe()
      ;(c.command as any)["cmd" + i] = cmd
    }
  }
  if (maybe(0.5)) c.permission = permission()
  if (maybe(0.4)) {
    c.provider = {}
    for (let i = 0; i < 1 + int(2); i++) {
      const p: Record<string, unknown> = {}
      if (maybe()) p.name = `Name ${word()}`
      if (maybe()) p.env = Array.from({ length: 1 + int(2) }, () => word().toUpperCase() + "_KEY")
      ;(c.provider as any)["prov" + i] = p
    }
  }
  return c
}

const split = (m: any) => (m ? `${m.providerID}/${m.model}` : undefined)
const clean = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined))

// Neutral view of the effective settings: only fields both loaders model.
function project(enc: any) {
  const agents: Record<string, unknown> = {}
  for (const [name, a] of Object.entries<any>(enc.agents ?? {})) {
    if (name === "title") continue // small_model
    agents[name] = clean({
      model: split(a.model),
      prompt: a.system,
      description: a.description,
      mode: a.mode,
      hidden: a.hidden,
      color: a.color,
      steps: a.steps,
      disabled: a.disabled,
    })
  }
  const commands: Record<string, unknown> = {}
  for (const [name, c] of Object.entries<any>(enc.commands ?? {}))
    commands[name] = clean({ template: c.template, description: c.description, agent: c.agent, model: split(c.model), subagent: c.subagent })
  const permissions: Record<string, [string, string][]> = {}
  for (const r of enc.permissions ?? []) {
    const tool = r.action === "shell" ? "bash" : r.action
    ;(permissions[tool] ??= []).push([r.resource, r.effect])
  }
  const providers: Record<string, unknown> = {}
  for (const [id, p] of Object.entries<any>(enc.providers ?? {})) providers[id] = clean({ name: p.name, env: p.env })
  return clean({
    model: split(enc.model),
    small_model: split(enc.agents?.title?.model),
    default_agent: enc.default_agent,
    username: enc.username,
    update: enc.update,
    shell: enc.shell,
    instructions: enc.instructions,
    agents,
    commands,
    permissions,
    providers,
  })
}

let n = 0
for (let attempt = 0; n < 60 && attempt < 500; attempt++) {
  const cfg = legacyConfig()
  const res = ConfigNormalize.normalize(cfg)
  if (res.type !== "normalized" || res.diagnostics.length > 0) continue
  const name = `case-${String(++n).padStart(3, "0")}`
  const body = JSON.stringify(cfg, null, 2)
  // Same data, written as JSONC with a comment and a trailing comma.
  const text = `// generated legacy config ${name}\n` + body.replace(/\n}$/, ",\n}") + "\n"
  writeFileSync(join(out, `${name}.jsonc`), text)
  writeFileSync(join(out, `${name}.oracle.json`), JSON.stringify(project(res.encoded), null, 2) + "\n")
}
console.log(`recorded ${n} cases`)
