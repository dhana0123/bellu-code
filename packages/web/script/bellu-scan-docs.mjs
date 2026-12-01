// Generates and checks the bellu-scan documentation.
//
//   bun script/bellu-scan-docs.mjs generate            write the generated pages
//   bun script/bellu-scan-docs.mjs generate --check    fail when a committed page differs from the generator output
//   bun script/bellu-scan-docs.mjs coverage            every CLI flag, engine and rule has a page (Req 41.8, 41.12)
//   bun script/bellu-scan-docs.mjs links               internal links and anchors of the bellu-scan pages
//   bun script/bellu-scan-docs.mjs examples            run the code examples against the binary (Req 41.17)
//   bun script/bellu-scan-docs.mjs all                 generate --check, coverage, links, examples
//
// The binary is BELLU_SCAN_BIN, or `bellu-scan` on PATH. The generator reads `bellu-scan meta cli` and
// `bellu-scan meta rules`. A code block that follows a `{/* not-runnable */}` line is skipped by `examples`.
import { execFileSync, spawnSync } from "node:child_process"
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs"
import { dirname, join, relative, resolve } from "node:path"
import { fileURLToPath } from "node:url"
import { tmpdir } from "node:os"

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const docsRoot = join(web, "src/content/docs")
const section = join(docsRoot, "bellu-scan")
const rulesDir = join(section, "rules")
const bin = process.env.BELLU_SCAN_BIN || "bellu-scan"
const ENGINES = ["secrets", "sbom", "vuln", "iac", "code", "crypto", "ai"]
const CLI_START = "{/* generated:cli:start (script/bellu-scan-docs.mjs, from `bellu-scan meta cli`) */}"
const CLI_END = "{/* generated:cli:end */}"
const NOT_RUNNABLE = "{/* not-runnable */}"

function meta(what) {
  const out = execFileSync(bin, ["meta", what], { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 })
  return JSON.parse(out)
}

// MDX treats `{`, `}` and `<` as syntax outside code spans.
function mdx(text) {
  return String(text)
    .split(/(`[^`]*`)/)
    .map((part, i) =>
      i % 2 === 1 ? part : part.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/\{/g, "&#123;").replace(/\}/g, "&#125;"),
    )
    .join("")
}
const cell = (text) => mdx(text).replace(/\|/g, "\\|").replace(/\n/g, " ")
const code = (text) => "`" + String(text).replace(/`/g, "") + "`"
const yamlStr = (text) => JSON.stringify(String(text))
const cap = (text) => (text === "ai" ? "AI" : text.charAt(0).toUpperCase() + text.slice(1))

// ---------------------------------------------------------------- CLI section

function flagName(a) {
  const names = []
  if (a.short) names.push("-" + a.short)
  if (a.long) names.push("--" + a.long)
  return names.map(code).join(", ")
}

function cliSection(cli) {
  const lines = []
  const scan = cli.subcommands.find((c) => c.name === "scan")
  const flags = scan.arguments.filter((a) => !a.positional)
  const positional = scan.arguments.filter((a) => a.positional)
  const walk = (cmd, path, out) => {
    for (const s of cmd.subcommands ?? []) {
      const p = [...path, s.name]
      if (!(s.subcommands ?? []).length) out.push({ path: p, cmd: s })
      walk(s, p, out)
    }
    return out
  }
  const leaves = walk(cli, [], [])

  lines.push("## Commands", "", "| Command | Purpose |", "| ------- | ------- |")
  lines.push(`| ${code("bellu-scan [OPTIONS] [TARGET]")} | ${cell(cli.about)} |`)
  for (const { path, cmd } of leaves) {
    const args = cmd.arguments
      .filter((a) => a.positional)
      .map((a) => (a.required ? ` <${a.value_names[0]}>` : ` [${a.value_names[0]}]`))
      .join("")
    const opt = cmd.arguments.some((a) => !a.positional) ? " [OPTIONS]" : ""
    lines.push(`| ${code(`bellu-scan ${path.join(" ")}${opt}${args}`)} | ${cell(cmd.about)} |`)
  }
  lines.push("")

  lines.push("## Scan flags", "", "| Flag | Value | Default | Description |", "| ---- | ----- | ------- | ----------- |")
  for (const a of positional) {
    lines.push(`| ${code(`[${a.value_names[0]}]`)} | ${a.value_names[0].toLowerCase()} | unset | ${cell(a.help)} |`)
  }
  for (const a of flags) {
    const value = a.takes_value ? code(a.value_names[0]) : ""
    const def = a.default?.length ? code(a.default.join(",")) : a.takes_value ? "unset" : "off"
    lines.push(`| ${flagName(a)} | ${value} | ${def} | ${cell(a.help)} |`)
  }
  lines.push("")

  const scanIds = new Set(scan.arguments.map((a) => a.id))
  const root = cli.arguments.filter((a) => !scanIds.has(a.id) && !a.positional)
  lines.push("## Other flags", "", "| Flag | Description |", "| ---- | ----------- |")
  for (const a of root) lines.push(`| ${flagName(a)} | ${cell(a.help)} |`)
  lines.push("| `-h`, `--help` | Print help. |", "")

  for (const { path, cmd } of leaves) {
    if (!cmd.arguments.length || path.join(" ") === "scan") continue
    lines.push(`## ${code(path.join(" "))} flags`, "", "| Argument | Required | Description |", "| -------- | -------- | ----------- |")
    for (const a of cmd.arguments) {
      const name = a.positional ? code(`<${a.value_names[0]}>`) : flagName(a)
      lines.push(`| ${name} | ${a.required ? "yes" : "no"} | ${cell(a.help ?? "")} |`)
    }
    lines.push("")
  }
  return lines.join("\n")
}

function expectedCli(cli, current) {
  const start = current.indexOf(CLI_START)
  const end = current.indexOf(CLI_END)
  if (start < 0 || end < start) throw new Error(`cli.mdx needs the markers ${CLI_START} and ${CLI_END}`)
  return current.slice(0, start) + CLI_START + "\n\n" + cliSection(cli) + "\n" + current.slice(end)
}

// ---------------------------------------------------------------- Rule pages

// One page per engine, and per provider for `iac` (530 rules). A page per rule would add 768 pages, and
// Starlight renders each page once per locale (about 14,000 pages in all), which took 5m20s to build.
const family = (rule) => (rule.engine === "iac" ? `iac-${rule.id.split(".")[1]}` : rule.engine)
const familyTitle = (name) => (name.startsWith("iac-") ? `IaC rules: ${name.slice(4)}` : `${cap(name)} rules`)
const rulePath = (rule) => `rules/${family(rule)}.mdx`
const ruleAnchor = (rule) => slugify(rule.id)
const ruleUrl = (rule) => `/docs/bellu-scan/rules/${family(rule)}#${ruleAnchor(rule)}`
const GENERATED = "{/* Generated by script/bellu-scan-docs.mjs from `bellu-scan meta rules`. Do not edit. */}"

function cweLink(cwe) {
  const n = /^CWE-(\d+)$/.exec(cwe)
  return n ? `[${cwe}](https://cwe.mitre.org/data/definitions/${n[1]}.html)` : mdx(cwe)
}

const SEVERITIES = ["critical", "high", "medium", "low", "info"]

function ruleSection(rule) {
  const lines = [`## ${code(rule.id)}`, "", `**${mdx(rule.title)}**`, "", mdx(rule.description) + (/[.!?]$/.test(rule.description) ? "" : "."), ""]
  lines.push(`- Severity: ${code(rule.severity)}`)
  lines.push(`- Kind: ${code(rule.kind)}`)
  if (rule.languages?.length) lines.push(`- Languages: ${rule.languages.map(code).join(", ")}`)
  lines.push(`- CWE: ${rule.cwe?.length ? rule.cwe.map(cweLink).join(", ") : "none"}`)
  lines.push(`- OWASP: ${rule.owasp?.length ? rule.owasp.map(cell).join(", ") : "none"}`)
  if (rule.tags?.length) lines.push(`- Tags: ${rule.tags.map(code).join(", ")}`)
  lines.push(`- Source file: ${code(`bellu-scan/${rule.path}`)}`, "")
  lines.push(`Resolution: ${mdx(rule.resolution || "none given.")}`, "")
  return lines.join("\n")
}

function familyPage(name, rules, pack) {
  const engine = name.split("-")[0]
  const counts = {}
  for (const r of rules) counts[r.severity] = (counts[r.severity] ?? 0) + 1
  const summary = SEVERITIES.filter((s) => counts[s]).map((s) => `${counts[s]} ${code(s)}`)
  const lines = [
    "---",
    `title: ${yamlStr(familyTitle(name))}`,
    `description: ${yamlStr(`Every built-in ${name.replace("-", " ")} rule with severity, CWE, OWASP and resolution.`)}`,
    "tableOfContents: false",
    "---",
    GENERATED,
    "",
    `Rule pack ${code(pack)} has ${rules.length} rules here: ${summary.join(", ")}. The [${engine} engine page](/docs/bellu-scan/engines/${engine}) describes what the engine scans.`,
    "",
    "| Rule | Severity | Title |",
    "| ---- | -------- | ----- |",
    ...rules.map((r) => `| [${code(r.id)}](#${ruleAnchor(r)}) | ${code(r.severity)} | ${cell(r.title)} |`),
    "",
    ...rules.map(ruleSection),
  ]
  return lines.join("\n")
}

function rulesIndex(groups, total, pack) {
  const lines = [
    "---",
    "title: Rule catalogue",
    'description: "Every rule of the built-in bellu-scan rule pack, by engine."',
    "---",
    GENERATED,
    "",
    `Rule pack ${code(pack)} ships ${total} rule files. Each rule has a section with its ID, severity, description, CWE and OWASP mappings and resolution. The pages are generated from ${code("bellu-scan meta rules")}. The ${code("sbom")} and ${code("vuln")} engines have no rule files.`,
    "",
    "| Page | Rules |",
    "| ---- | ----- |",
    ...[...groups].map(([name, rules]) => `| [${familyTitle(name)}](/docs/bellu-scan/rules/${name}) | ${rules.length} |`),
    "",
    "To write your own rule, see [Writing custom rules](/docs/bellu-scan/rule-authoring).",
    "",
  ]
  return lines.join("\n")
}

// ---------------------------------------------------------------- Generate

function expectedFiles() {
  const cli = meta("cli")
  const pack = meta("rules")
  const rules = [...pack.rules].sort((a, b) => (a.id < b.id ? -1 : 1))
  const files = new Map()
  const groups = new Map()
  for (const r of rules) {
    if (!ENGINES.includes(r.engine)) throw new Error(`rule ${r.id} has unknown engine ${r.engine}`)
    if (!groups.has(family(r))) groups.set(family(r), [])
    groups.get(family(r)).push(r)
  }
  const anchors = new Set(rules.map(ruleAnchor))
  if (anchors.size !== rules.length) throw new Error("two rule IDs map to the same anchor")
  files.set(join(rulesDir, "index.mdx"), rulesIndex(groups, rules.length, pack.rule_pack_version))
  for (const [name, list] of groups) files.set(join(rulesDir, `${name}.mdx`), familyPage(name, list, pack.rule_pack_version))
  const cliFile = join(section, "cli.mdx")
  files.set(cliFile, expectedCli(cli, readFileSync(cliFile, "utf8")))
  return { files, cli, rules }
}

function listFiles(dir) {
  if (!existsSync(dir)) return []
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? listFiles(join(dir, e.name)) : [join(dir, e.name)],
  )
}

function pruneEmpty(dir) {
  if (!existsSync(dir)) return
  for (const e of readdirSync(dir, { withFileTypes: true })) if (e.isDirectory()) pruneEmpty(join(dir, e.name))
  if (dir !== rulesDir && !readdirSync(dir).length) rmSync(dir, { recursive: true })
}

function generate(check) {
  const { files } = expectedFiles()
  const stale = listFiles(rulesDir).filter((f) => !files.has(f))
  const drift = []
  for (const [file, text] of files) {
    if (!existsSync(file) || readFileSync(file, "utf8") !== text) drift.push(file)
  }
  if (check) {
    const rel = (f) => relative(web, f)
    if (drift.length || stale.length) {
      for (const f of drift) console.error(`out of date: ${rel(f)}`)
      for (const f of stale) console.error(`stale (no such rule): ${rel(f)}`)
      console.error("The generated bellu-scan pages differ from `bellu-scan meta`. Run `bun script/bellu-scan-docs.mjs generate` and commit the result.")
      return 1
    }
    console.log(`generated pages are current (${files.size} files)`)
    return 0
  }
  for (const f of stale) rmSync(f)
  pruneEmpty(rulesDir)
  for (const f of drift) {
    mkdirSync(dirname(f), { recursive: true })
    writeFileSync(f, files.get(f))
  }
  console.log(`wrote ${drift.length} of ${files.size} files, removed ${stale.length}`)
  return 0
}

// ---------------------------------------------------------------- Coverage

function coverage() {
  const { files, cli, rules } = expectedFiles()
  const errors = []
  for (const e of ENGINES) {
    if (!existsSync(join(section, "engines", `${e}.mdx`))) errors.push(`engine ${e} has no engine page`)
  }
  for (const r of rules) {
    const f = join(section, rulePath(r))
    if (!existsSync(f) || !headingsOf(readFileSync(f, "utf8")).has(ruleAnchor(r))) errors.push(`rule ${r.id} has no catalogue entry in ${relative(web, f)}`)
  }
  const cliText = files.get(join(section, "cli.mdx"))
  const walk = (c) => [...c.arguments, ...(c.subcommands ?? []).flatMap(walk)]
  for (const a of walk(cli)) {
    if (a.long && !cliText.includes(`--${a.long}`)) errors.push(`flag --${a.long} is not on the CLI page`)
  }
  const names = (c, p = "") => (c.subcommands ?? []).flatMap((s) => [`${p}${s.name}`, ...names(s, `${p}${s.name} `)])
  for (const n of names(cli)) {
    if (!cliText.includes(`bellu-scan ${n}`)) errors.push(`subcommand ${n} is not on the CLI page`)
  }
  report("coverage", errors)
  return errors.length ? 1 : 0
}

function report(name, errors) {
  for (const e of errors) console.error(`${name}: ${e}`)
  if (!errors.length) console.log(`${name}: ok`)
}

// ---------------------------------------------------------------- Links

function slugify(heading) {
  // Matches github-slugger for the headings used in these pages.
  return heading
    .toLowerCase()
    .replace(/<[^>]+>/g, "")
    .replace(/[^\p{L}\p{N}\s_-]/gu, "")
    .trim()
    .replace(/\s/g, "-")
}

function stripFences(text) {
  return text.replace(/^(```|~~~)[^\n]*\n[\s\S]*?^\1[ \t]*$/gm, "")
}

function stripCode(text) {
  return text.replace(/^(```|~~~)[^\n]*\n[\s\S]*?^\1[ \t]*$/gm, "").replace(/`[^`\n]*`/g, "")
}

function headingsOf(text) {
  const out = new Set()
  for (const m of stripFences(text).matchAll(/^#{1,6}\s+(.+?)\s*#*\s*$/gm)) {
    out.add(slugify(m[1].replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/\*/g, "")))
  }
  return out
}

function pageFor(urlPath) {
  const rel = urlPath.replace(/^\/docs\/?/, "").replace(/\/$/, "")
  for (const c of [`${rel}.mdx`, `${rel}.md`, join(rel, "index.mdx"), join(rel, "index.md")]) {
    const f = join(docsRoot, c)
    if (rel && existsSync(f) && statSync(f).isFile()) return f
  }
  return undefined
}

function links() {
  const errors = []
  const cache = new Map()
  const read = (f) => cache.get(f) ?? (cache.set(f, readFileSync(f, "utf8")), cache.get(f))
  for (const file of listFiles(section).filter((f) => f.endsWith(".mdx"))) {
    const text = stripCode(read(file))
    const own = relative(web, file)
    for (const m of text.matchAll(/\]\(([^)\s]+)\)/g)) {
      const href = m[1]
      if (/^(https?:|mailto:)/.test(href)) continue
      const [path, hash] = href.split("#")
      let target = file
      if (path) {
        if (!path.startsWith("/docs")) {
          errors.push(`${own}: link ${href} is neither absolute under /docs nor external`)
          continue
        }
        target = pageFor(path)
        if (!target) {
          errors.push(`${own}: ${href} points to no page`)
          continue
        }
      }
      if (hash && !headingsOf(read(target)).has(hash)) errors.push(`${own}: ${href} points to no heading`)
    }
  }
  report("links", errors)
  return errors.length ? 1 : 0
}

// ---------------------------------------------------------------- Examples

function blocks(text) {
  const out = []
  const lines = text.split("\n")
  let prev = ""
  for (let i = 0; i < lines.length; i++) {
    const m = /^```(\w*)\s*$/.exec(lines[i])
    if (m) {
      const body = []
      let j = i + 1
      while (j < lines.length && !/^```\s*$/.test(lines[j])) body.push(lines[j++])
      out.push({ lang: m[1], body: body.join("\n"), skip: prev.trim() === NOT_RUNNABLE, line: i + 1 })
      i = j
    } else if (lines[i].trim() !== "") prev = lines[i]
  }
  return out
}

function examples() {
  const errors = []
  const dir = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "bellu-scan-docs-"))
  const binDir = join(dir, "bin")
  mkdirSync(binDir)
  const resolved = bin.includes("/") ? resolve(bin) : execFileSync("which", [bin], { encoding: "utf8" }).trim()
  writeFileSync(join(binDir, "bellu-scan"), `#!/bin/sh\nexec "${resolved}" "$@"\n`, { mode: 0o755 })
  const work = join(dir, "work")
  mkdirSync(join(work, "team-rules"), { recursive: true })
  writeFileSync(join(work, "app.py"), "import subprocess\nsubprocess.run('ls')\n")
  writeFileSync(join(work, "requirements.txt"), "requests==2.31.0\n")
  const env = { ...process.env, PATH: `${binDir}:${process.env.PATH}`, BELLU_SCAN_OFFLINE: "1", NO_COLOR: "1" }
  const files = listFiles(section).filter((f) => f.endsWith(".mdx") && !f.startsWith(rulesDir))
  const bash = []
  let yamlCount = 0
  for (const file of files) {
    const own = relative(web, file)
    for (const b of blocks(readFileSync(file, "utf8"))) {
      if (b.skip) continue
      const where = `${own}:${b.line}`
      if (b.lang === "yaml" || b.lang === "yml") {
        writeFileSync(join(work, "team-rules", `example-${++yamlCount}.yml`), b.body + "\n")
      } else if (b.lang === "bash") {
        bash.push({ where, body: b.body })
      } else if (b.lang === "rego" || b.lang === "json" || b.lang === "toml") {
        errors.push(`${where}: a ${b.lang} block needs the not-runnable marker or a different language`)
      }
    }
  }
  // 1. Rule examples: `rules test`.
  if (yamlCount) {
    const r = spawnSync(bin, ["rules", "test", "team-rules"], { cwd: work, env, encoding: "utf8" })
    if (r.status !== 0) errors.push(`rules test failed (exit ${r.status}):\n${r.stdout}${r.stderr}`)
  }
  // 2. Shell examples: every command must start with bellu-scan; exit 0 or 1 is a pass (1 means findings).
  for (const { where, body } of bash) {
    const cmds = body.split("\n").filter((l) => l.trim() && !l.trim().startsWith("#") && l.trim() !== "echo $?")
    for (const cmd of cmds) {
      if (!/^([A-Z_]+=\S+\s+)*bellu-scan(\s|$)/.test(cmd)) {
        errors.push(`${where}: \`${cmd}\` is not a bellu-scan command; mark the block not-runnable`)
        continue
      }
      const r = spawnSync("sh", ["-c", cmd], { cwd: work, env, encoding: "utf8", timeout: 120000 })
      if (r.status !== 0 && r.status !== 1) errors.push(`${where}: \`${cmd}\` exited ${r.status}\n${r.stderr}`)
    }
  }
  rmSync(dir, { recursive: true, force: true })
  report(`examples (${yamlCount} rule blocks, ${bash.length} shell blocks)`, errors)
  return errors.length ? 1 : 0
}

// ---------------------------------------------------------------- Main

const [cmd = "all", ...rest] = process.argv.slice(2)
const check = rest.includes("--check")
const commands = {
  generate: () => generate(check),
  coverage,
  links,
  examples,
  all: () => Math.max(generate(true), coverage(), links(), examples()),
}
if (!commands[cmd]) {
  console.error(`unknown command ${cmd}; use ${Object.keys(commands).join(", ")}`)
  process.exit(2)
}
process.exit(commands[cmd]())
