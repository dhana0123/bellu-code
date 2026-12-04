// Versioned bellu-scan docs (Req 41.21): one frozen copy of the bellu-scan section for each release.
//
//   bun script/bellu-scan-docs-versions.mjs snapshot <version> [--force]   copy the section to bellu-scan-versions/<version>
//   bun script/bellu-scan-docs-versions.mjs check                          every released version in the CHANGELOG has a snapshot
//
// A snapshot lives in src/content/docs/bellu-scan-versions/<version>/ and is served at /docs/bellu-scan-versions/<version>/.
// Links to the section are rewritten to the snapshot, a note above each page names the version, and the page is left out
// of the search index so a search returns the current pages only. The current section keeps its own URL.
// Run `snapshot` when a release is cut, after `generate`, so the CLI and rule pages match that release.
// The `check` step reads ../../bellu-scan/CHANGELOG.md; a heading `## [x.y.z]` is a released version.
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs"
import { dirname, join, relative, resolve } from "node:path"
import { fileURLToPath } from "node:url"

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const docsRoot = join(web, "src/content/docs")
const section = join(docsRoot, "bellu-scan")
const versionsRoot = join(docsRoot, "bellu-scan-versions")
const changelog = resolve(web, "../../bellu-scan/CHANGELOG.md")
const VERSION = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/

function listFiles(dir) {
  if (!existsSync(dir)) return []
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? listFiles(join(dir, e.name)) : [join(dir, e.name)],
  )
}

// Links of the form /docs/bellu-scan, /docs/bellu-scan/..., with an optional fragment, go to the snapshot.
export function rewrite(text, version) {
  return text.replace(/\/docs\/bellu-scan(?=[/#)"'\s]|$)/g, `/docs/bellu-scan-versions/${version}`)
}

// Adds the version note, the search exclusion and the edit-link removal to the front matter of a page.
export function stamp(text, version) {
  const m = /^---\n([\s\S]*?)\n---\n/.exec(text)
  if (!m) throw new Error("page has no front matter")
  const front = `${m[1]}\npagefind: false\neditUrl: false`
  const note = `:::caution\nThis is the documentation of bellu-scan ${version}. [Read the current version](/docs/bellu-scan/overview).\n:::\n`
  return `---\n${front}\n---\n${note}${text.slice(m[0].length)}`
}

function snapshot(version, force) {
  if (!VERSION.test(version)) {
    console.error(`snapshot: "${version}" is not a version like 1.2.3`)
    return 2
  }
  const dest = join(versionsRoot, version)
  if (existsSync(dest)) {
    if (!force) {
      console.error(`snapshot: ${relative(web, dest)} exists; a released version is frozen (use --force to replace it)`)
      return 1
    }
    rmSync(dest, { recursive: true })
  }
  let n = 0
  for (const file of listFiles(section)) {
    const out = join(dest, relative(section, file))
    mkdirSync(dirname(out), { recursive: true })
    if (file.endsWith(".mdx") || file.endsWith(".md")) {
      writeFileSync(out, stamp(rewrite(readFileSync(file, "utf8"), version), version))
      n++
    }
  }
  console.log(`snapshot: ${n} pages written to ${relative(web, dest)}`)
  return 0
}

function releasedVersions() {
  if (!existsSync(changelog)) return []
  return [...readFileSync(changelog, "utf8").matchAll(/^## \[(\d+\.\d+\.\d+[^\]]*)\]/gm)].map((m) => m[1])
}

function check() {
  const errors = []
  const released = releasedVersions()
  const have = existsSync(versionsRoot) ? readdirSync(versionsRoot).filter((f) => statSync(join(versionsRoot, f)).isDirectory()) : []
  for (const v of released) {
    if (!have.includes(v)) errors.push(`released version ${v} has no snapshot in ${relative(web, versionsRoot)}/${v}`)
  }
  for (const v of have) {
    if (!VERSION.test(v)) errors.push(`${relative(web, join(versionsRoot, v))} is not a version folder`)
    const files = listFiles(join(versionsRoot, v)).filter((f) => f.endsWith(".mdx"))
    if (!files.length) errors.push(`snapshot ${v} has no pages`)
    for (const f of files) {
      const text = readFileSync(f, "utf8")
      const own = relative(web, f)
      if (!text.includes("pagefind: false")) errors.push(`${own}: not excluded from search`)
      if (!text.includes(`documentation of bellu-scan ${v}`)) errors.push(`${own}: no version note`)
      if (/\]\(\/docs\/bellu-scan(?:\/|#|\))/.test(text.replace(/:::caution[\s\S]*?:::/, ""))) {
        errors.push(`${own}: links to the current section instead of the snapshot`)
      }
      for (const m of text.matchAll(/\]\(\/docs\/bellu-scan-versions\/([^/)#\s]+)\/([^)#\s]*?)\/?(?:#[^)\s]*)?\)/g)) {
        if (m[1] !== v) continue
        const rel = m[2]
        const ok = [`${rel}.mdx`, join(rel, "index.mdx")].some((c) => existsSync(join(versionsRoot, v, c)))
        if (!ok) errors.push(`${own}: link to a page that is not in the snapshot: ${m[0]}`)
      }
    }
  }
  for (const e of errors) console.error(`versions: ${e}`)
  console.log(`versions: ${released.length} released, ${have.length} snapshot(s)${errors.length ? `, ${errors.length} error(s)` : ", ok"}`)
  return errors.length ? 1 : 0
}

const [cmd, ...rest] = process.argv.slice(2)
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  let code
  if (cmd === "snapshot" && rest[0]) code = snapshot(rest[0], rest.includes("--force"))
  else if (cmd === "check") code = check()
  else {
    console.error("usage: bellu-scan-docs-versions.mjs snapshot <version> [--force] | check")
    code = 2
  }
  process.exit(code)
}
