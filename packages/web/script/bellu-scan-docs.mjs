// Generates and checks the bellu-scan documentation.
//
//   bun script/bellu-scan-docs.mjs generate            write the generated pages
//   bun script/bellu-scan-docs.mjs generate --check    fail when a committed page differs from the generator output
//   bun script/bellu-scan-docs.mjs coverage            every CLI flag, engine and rule has a page (Req 41.8, 41.12)
//   bun script/bellu-scan-docs.mjs links               internal links and anchors of the bellu-scan pages
//   bun script/bellu-scan-docs.mjs examples            run the code examples against the binary (Req 41.17)
//   bun script/bellu-scan-docs.mjs i18n                translated pages and the untranslated-page notice of every locale (Req 41.18, 41.19)
//   bun script/bellu-scan-docs.mjs search              after `astro build`: bellu-scan pages are in the search index of every locale (Req 41.20)
//   bun script/bellu-scan-docs.mjs notes [--remote]    Study_Notes have a Decisions section; with --remote, no new upstream major since the study (Req 43.10)
//   bun script/bellu-scan-docs.mjs all                 generate --check, coverage, links, i18n, examples
//
// The binary is BELLU_SCAN_BIN, or `bellu-scan` on PATH. The generator reads `bellu-scan meta cli` and
// `bellu-scan meta rules`. A code block that follows a `{/* not-runnable */}` line is skipped by `examples`.
import { execFileSync, spawnSync } from "node:child_process"
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs"
import { dirname, join, relative, resolve } from "node:path"
import { fileURLToPath } from "node:url"
import { homedir, tmpdir } from "node:os"

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const docsRoot = join(web, "src/content/docs")
const section = join(docsRoot, "bellu-scan")
const i18nDir = join(web, "src/content/i18n")
// The Cloudflare adapter writes the static site to dist/client.
const dist = existsSync(join(web, "dist/client/docs")) ? join(web, "dist/client") : join(web, "dist")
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
  if (rule.autofix) lines.push("- Autofix: yes, see [`--apply-fixes`](/docs/bellu-scan/engines/code#suggested-fixes)")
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
  const found = (r) => {
    for (const c of [`${r}.mdx`, `${r}.md`, join(r, "index.mdx"), join(r, "index.md")]) {
      const f = join(docsRoot, c)
      if (r && existsSync(f) && statSync(f).isFile()) return f
    }
    return undefined
  }
  // A locale page that is not translated is served from the English page (Req 41.19).
  const loc = locales().find((l) => rel.startsWith(`${l}/`))
  return found(rel) ?? (loc ? found(rel.slice(loc.length + 1)) : undefined)
}

function links() {
  const errors = []
  const cache = new Map()
  const read = (f) => cache.get(f) ?? (cache.set(f, readFileSync(f, "utf8")), cache.get(f))
  for (const file of [...listFiles(section), ...translatedPages().map((t) => t.file)].filter((f) => f.endsWith(".mdx"))) {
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

// ---------------------------------------------------------------- i18n

// The Docs_Site locales are the files in src/content/i18n other than en.json. Starlight serves an untranslated
// page from the English page and shows `i18n.untranslatedContent` above it, so a locale that lacks the string would
// show the notice in English or not at all.
function locales() {
  return readdirSync(i18nDir)
    .filter((f) => f.endsWith(".json") && f !== "en.json")
    .map((f) => f.slice(0, -5).toLowerCase())
    .sort()
}

function localeFile(loc) {
  return readdirSync(i18nDir).find((f) => f.toLowerCase() === `${loc}.json`)
}

// Every `<locale>/bellu-scan/**/*.mdx`, with the path of its English page.
function translatedPages() {
  return locales().flatMap((loc) =>
    listFiles(join(docsRoot, loc, "bellu-scan"))
      .filter((f) => f.endsWith(".mdx"))
      .map((file) => ({ loc, file, english: join(section, relative(join(docsRoot, loc, "bellu-scan"), file)) })),
  )
}

// The pages every locale must translate. Each other page falls back to English with the notice.
const TRANSLATED_REQUIRED = ["overview.mdx"]

function fences(text) {
  return blocks(text).map((b) => `${b.lang}\n${b.body}`)
}

function i18n() {
  const errors = []
  const locs = locales()
  const pages = translatedPages()
  const noticeOf = new Map()
  for (const loc of locs) {
    const f = localeFile(loc)
    const notice = JSON.parse(readFileSync(join(i18nDir, f), "utf8"))["i18n.untranslatedContent"]
    if (typeof notice !== "string" || !notice.trim()) errors.push(`${f} has no i18n.untranslatedContent notice (Req 41.19)`)
    else noticeOf.set(loc, notice)
    if (!existsSync(join(docsRoot, loc))) errors.push(`locale ${loc} has no folder in src/content/docs`)
    for (const req of TRANSLATED_REQUIRED) {
      if (!existsSync(join(docsRoot, loc, "bellu-scan", req))) errors.push(`locale ${loc} has no translated bellu-scan/${req} (Req 41.18)`)
    }
  }
  const en = JSON.parse(readFileSync(join(i18nDir, "en.json"), "utf8"))["i18n.untranslatedContent"]
  const seen = new Map()
  for (const [loc, notice] of noticeOf) {
    if (notice === en) errors.push(`locale ${loc} has the English untranslated-page notice`)
    if (seen.has(notice)) errors.push(`locales ${seen.get(notice)} and ${loc} have the same untranslated-page notice`)
    seen.set(notice, loc)
  }
  for (const { loc, file, english } of pages) {
    const own = relative(web, file)
    if (!existsSync(english)) {
      errors.push(`${own}: no English page ${relative(web, english)}`)
      continue
    }
    const text = readFileSync(file, "utf8")
    if (/\{\/\* generated:/.test(text) || text.includes("Generated by script/bellu-scan-docs.mjs")) {
      errors.push(`${own}: generated pages are not translated; the English page is shown`)
    }
    const a = fences(readFileSync(english, "utf8"))
    const b = fences(text)
    if (a.join("\n\0") !== b.join("\n\0")) errors.push(`${own}: code blocks differ from the English page; translate prose only`)
    for (const m of stripCode(text).matchAll(/\]\(([^)\s]+)\)/g)) {
      const href = m[1]
      if (href.startsWith("/docs/bellu-scan")) errors.push(`${own}: link ${href} leaves ${loc}; use /docs/${loc}/bellu-scan/...`)
    }
  }
  const total = listFiles(section).filter((f) => f.endsWith(".mdx") && !f.startsWith(rulesDir)).length
  const counts = locs.map((l) => `${l} ${pages.filter((p) => p.loc === l).length}`).join(", ")
  console.log(`i18n: translated pages of ${total} hand-written pages: ${counts}; the others fall back to English with the notice`)
  report("i18n", errors)
  return errors.length ? 1 : 0
}

// ---------------------------------------------------------------- Search (needs `astro build`)

function search() {
  const errors = []
  const root = join(dist, "docs")
  if (!existsSync(root)) {
    console.error("search: dist/docs is missing; run `astro build` first")
    return 1
  }
  const notice = (loc) => JSON.parse(readFileSync(join(i18nDir, localeFile(loc)), "utf8"))["i18n.untranslatedContent"]
  const html = listFiles(root).filter((f) => f.endsWith(".html"))
  const bellu = html.filter((f) => /\/bellu-scan\//.test(f))
  let checked = 0
  for (const f of bellu) {
    const text = readFileSync(f, "utf8")
    const rel = relative(root, f)
    checked++
    if (!text.includes("data-pagefind-body")) errors.push(`${rel}: not in the search index (no data-pagefind-body)`)
    if (text.includes("data-pagefind-ignore")) errors.push(`${rel}: has data-pagefind-ignore`)
  }
  for (const loc of ["root", ...locales()]) {
    const prefix = loc === "root" ? "bellu-scan" : `${loc}/bellu-scan`
    const pages = bellu.filter((f) => relative(root, f).startsWith(prefix + "/"))
    if (!pages.length) errors.push(`locale ${loc} has no built bellu-scan page`)
    if (loc === "root") continue
    // A fallback page shows the notice; a translated page does not.
    for (const f of pages) {
      const rel = relative(root, f).slice(loc.length + "/bellu-scan/".length)
      const translated = existsSync(join(docsRoot, loc, "bellu-scan", rel.replace(/\/index\.html$/, ".mdx")))
      const has = readFileSync(f, "utf8").includes(notice(loc).replace(/&/g, "&amp;"))
      if (!translated && !has) errors.push(`${relative(root, f)}: untranslated page without the notice (Req 41.19)`)
      if (translated && has) errors.push(`${relative(root, f)}: translated page shows the untranslated notice`)
    }
  }
  const entry = join(dist, "docs/pagefind/pagefind-entry.json")
  if (!existsSync(entry)) errors.push("dist/docs/pagefind/pagefind-entry.json is missing; the build wrote no search index")
  else {
    const langs = Object.keys(JSON.parse(readFileSync(entry, "utf8")).languages ?? {})
    // Pagefind keys are the page language tags (`de-de`, `zh-cn`); the locale folders use the short code.
    for (const l of ["en", "de", "ja", "zh-cn"]) if (!langs.some((k) => k === l || k.startsWith(l + "-"))) errors.push(`search index has no language ${l}`)
  }
  console.log(`search: ${checked} bellu-scan pages checked`)
  report("search", errors)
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
  writeFileSync(
    join(work, "vex.json"),
    JSON.stringify({ "@context": "https://openvex.dev/ns/v0.2.0", "@id": "https://example.com/vex/1", author: "docs", timestamp: "2024-01-01T00:00:00Z", version: 1, statements: [] }),
  )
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

// ---------------------------------------------------------------- Study_Note refresh (Req 43.10)
// The Reference_Corpus tools, the commit that was studied, and the major version of the tool at that commit.
// A tool whose upstream latest release has a higher major than `major` may have changed a behavior that a Study_Note
// records, so the check fails until the Study_Note is reviewed and `major` is raised here in the same change.
// Tools that still version as 0.x are reported only: their minor releases are not majors.
const CORPUS = [
  { dir: "0security", repo: "0sec-labs/0security", commit: "1ac6039", major: 0 },
  { dir: "syft", repo: "anchore/syft", commit: "83a542e", major: 1 },
  { dir: "grype", repo: "anchore/grype", commit: "0dcf9a9", major: 0 },
  { dir: "osv-scanner", repo: "google/osv-scanner", commit: "da227a2", major: 2 },
  { dir: "osv-scalibr", repo: "google/osv-scalibr", commit: "98c9601", major: 0 },
  { dir: "trivy", repo: "aquasecurity/trivy", commit: "e7c7720", major: 0 },
  { dir: "trivy-checks", repo: "aquasecurity/trivy-checks", commit: "671ed08", major: 2 },
  { dir: "gitleaks", repo: "gitleaks/gitleaks", commit: "5f6ec56", major: 8 },
  { dir: "trufflehog", repo: "trufflesecurity/trufflehog", commit: "2325546", major: 3 },
  { dir: "semgrep", repo: "semgrep/semgrep", commit: "c4dbe9e", major: 1 },
  { dir: "checkov", repo: "bridgecrewio/checkov", commit: "a8ee1c4", major: 3 },
  { dir: "kics", repo: "Checkmarx/kics", commit: "39fc33be", major: 2 },
]
const corpusRoot = process.env.BELLU_SCAN_REFERENCE || join(homedir(), "scanner-ref")
function latestTag(repo) {
  const r = spawnSync("git", ["ls-remote", "--tags", "--refs", `https://github.com/${repo}.git`], { encoding: "utf8", timeout: 60000 })
  if (r.status !== 0) return null
  const tags = r.stdout
    .split("\n")
    .map((l) => l.split("refs/tags/")[1])
    .filter((t) => t && /^v?\d+\.\d+/.test(t))
    .map((t) => ({ tag: t, v: t.replace(/^v/, "").split(/[.-]/).slice(0, 3).map((n) => parseInt(n, 10) || 0) }))
    .sort((a, b) => a.v[0] - b.v[0] || a.v[1] - b.v[1] || a.v[2] - b.v[2])
  return tags.length ? tags[tags.length - 1] : null
}
// Without `--remote` the check is offline: it verifies the Study_Notes and the recorded commits only.
function notes(remote) {
  const errors = []
  const dir = join(corpusRoot, "notes")
  if (!existsSync(dir)) {
    console.log(`notes: skipped, ${dir} does not exist (set BELLU_SCAN_REFERENCE)`)
    return 0
  }
  const readme = existsSync(join(corpusRoot, "README.md")) ? readFileSync(join(corpusRoot, "README.md"), "utf8") : ""
  const files = readdirSync(dir).filter((f) => f.endsWith(".md") && f !== "decisions-log.md")
  for (const f of files) {
    if (!/^#{2,3} Decisions\b/m.test(readFileSync(join(dir, f), "utf8"))) errors.push(`notes/${f}: no "Decisions for bellu-scan" section (Req 43.4)`)
  }
  for (const t of CORPUS) {
    if (readme && !readme.includes(`| ${t.dir} |`)) errors.push(`${t.dir}: not in ${corpusRoot}/README.md`)
    else if (readme && !new RegExp(`\\| ${t.dir} \\|[^\\n]*\\| ${t.commit}[0-9a-f]* \\|`).test(readme))
      errors.push(`${t.dir}: README commit differs from the studied commit ${t.commit}; review the Study_Notes and update CORPUS`)
    if (!remote) continue
    const latest = latestTag(t.repo)
    if (!latest) {
      console.log(`notes: ${t.dir}: could not read upstream tags`)
      continue
    }
    if (latest.v[0] > t.major) errors.push(`${t.dir}: upstream is ${latest.tag}, major ${latest.v[0]} > studied ${t.major}; update the Study_Note and raise major in CORPUS (Req 43.10)`)
    else if (t.major === 0 && latest.v[1] > 0) console.log(`notes: ${t.dir}: upstream ${latest.tag} (0.x, not a major)`)
  }
  console.log(`notes: ${files.length} Study_Notes, ${CORPUS.length} tools${remote ? ", upstream tags checked" : " (offline, use --remote for tags)"}`)
  report("notes", errors)
  return errors.length ? 1 : 0
}
// ---------------------------------------------------------------- Main

const [cmd = "all", ...rest] = process.argv.slice(2)
const check = rest.includes("--check")
const commands = {
  generate: () => generate(check),
  coverage,
  links,
  i18n,
  search,
  notes: () => notes(rest.includes("--remote")),
  examples,
  all: () => Math.max(generate(true), coverage(), links(), i18n(), examples()),
}
if (!commands[cmd]) {
  console.error(`unknown command ${cmd}; use ${Object.keys(commands).join(", ")}`)
  process.exit(2)
}
process.exit(commands[cmd]())
