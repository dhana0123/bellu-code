// OpenCode oracle for the live parity harness (spec opencode-parity-gaps, Req 17).
//
// Writes a temporary OpenCode config whose provider base URL points at the recording
// proxy, runs `opencode run --format json` from source in the workdir, and prints one
// JSON object on stdout:
//   { "events": [...], "text": "...", "exitCode": n, "stderr": "..." }
//
// The API key is only read from the environment variable named by --key-env. The config
// references it as {env:NAME} (OpenCode substitutes it at load time), so it is never
// written to disk, and every secret-looking env value is redacted from the output.
//
// Usage:
//   bun <this file> --ref /home/ubuntu/opencode-ref --home <tmp> --workdir <dir> \
//     --provider openai --model gpt-5.4 --base-url http://127.0.0.1:PORT/v1 \
//     --key-env OPENAI_API_KEY --prompt "..." [--package aisdk:@ai-sdk/openai-compatible] \
//     [--variant medium]
//
// CLI facts this relies on (checked against packages/cli/src/commands/commands.ts,
// commands/handlers/run.ts, run/run.ts, run/noninteractive.ts and server-process.ts):
// - `run` takes the message as positional args and the flags --model provider/model,
//   --format json (one JSON event per stdout line), --thinking (emit reasoning events),
//   --auto (auto-approve permissions), and the global --standalone (private server).
//   --model also takes provider/model#variant to pick a reasoning variant.
// - The private server is a child `bun src/index.ts serve` started in process.cwd(), and
//   the session directory is process.cwd(). The workdir is therefore the cwd. Bun reads
//   bunfig.toml (the @opentui/solid preload for .tsx) only from the cwd, so the preload is
//   passed through BUN_OPTIONS, which the child server inherits.
// - Config: OPENCODE_CONFIG names a config file; OPENCODE_CONFIG_PROJECT_DISABLE skips
//   project config; the global dirs follow XDG_* and OPENCODE_TEST_HOME / HOME.
// - Provider options live under providers.<id>.settings (baseURL, apiKey).
import { mkdirSync, writeFileSync } from "node:fs"
import { join } from "node:path"

function parse(argv: string[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (!a.startsWith("--")) throw new Error(`unexpected argument ${a}`)
    const v = argv[++i]
    if (v === undefined) throw new Error(`missing value for ${a}`)
    out[a.slice(2)] = v
  }
  return out
}

const args = parse(process.argv.slice(2))
for (const k of ["home", "workdir", "provider", "model", "base-url", "key-env", "prompt"]) {
  if (!args[k]) {
    console.error(`missing --${k}`)
    process.exit(2)
  }
}
const ref = args.ref || "/home/ubuntu/opencode-ref"
const cli = join(ref, "packages/cli")
const home = args.home
const keyEnv = args["key-env"]

const secrets = Object.entries(process.env)
  .filter(([k, v]) => v && v.length >= 8 && (k === keyEnv || /KEY|TOKEN|SECRET|PASSWORD/i.test(k)))
  .map(([, v]) => v as string)
  .sort((a, b) => b.length - a.length)
const redact = (s: string) => secrets.reduce((acc, v) => acc.split(v).join("[REDACTED]"), s)

for (const d of ["config", "data", "state", "cache"]) mkdirSync(join(home, d), { recursive: true })

const provider: Record<string, unknown> = {
  settings: { baseURL: args["base-url"], apiKey: `{env:${keyEnv}}` },
}
if (args.package) provider.package = args.package
const configPath = join(home, "opencode.json")
writeFileSync(configPath, JSON.stringify({ update: "disable", providers: { [args.provider]: provider } }, null, 2))

const preload = Bun.resolveSync("@opentui/solid/preload", cli)
const cmd = [
  process.execPath,
  join(cli, "src/index.ts"),
  "run",
  "--standalone",
  "--format",
  "json",
  "--thinking",
  "--auto",
  "--model",
  `${args.provider}/${args.model}${args.variant ? `#${args.variant}` : ""}`,
  args.prompt,
]
const proc = Bun.spawn(cmd, {
  cwd: args.workdir,
  stdin: "ignore",
  stdout: "pipe",
  stderr: "pipe",
  env: {
    ...process.env,
    BUN_OPTIONS: `--preload=${preload}`,
    HOME: home,
    OPENCODE_TEST_HOME: home,
    XDG_CONFIG_HOME: join(home, "config"),
    XDG_DATA_HOME: join(home, "data"),
    XDG_STATE_HOME: join(home, "state"),
    XDG_CACHE_HOME: join(home, "cache"),
    OPENCODE_CONFIG: configPath,
    OPENCODE_CONFIG_PROJECT_DISABLE: "1",
  },
})
const [stdout, stderr, exitCode] = await Promise.all([
  new Response(proc.stdout).text(),
  new Response(proc.stderr).text(),
  proc.exited,
])

const events: unknown[] = []
let text = ""
for (const line of stdout.split("\n")) {
  const t = line.trim()
  if (!t) continue
  try {
    const ev = JSON.parse(redact(t))
    events.push(ev)
    if (ev.type === "text" && typeof ev.part?.text === "string") text += ev.part.text
  } catch {
    // Non-JSON stdout lines are not events.
  }
}
console.log(JSON.stringify({ events, text, exitCode, stderr: redact(stderr) }))
