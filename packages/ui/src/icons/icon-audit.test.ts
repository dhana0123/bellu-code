import { describe, expect, test } from "bun:test"
import { readdirSync, readFileSync, statSync } from "node:fs"
import { join, relative } from "node:path"
import { iconNames } from "./catalog"
import { brandIcons } from "./brand-icons"
import migrationList from "./icon-migration-list.json"
import { auditIcons, formatIconAudit, type IconMigrationList } from "./icon-audit"

const repo = join(import.meta.dir, "../../../..")
const roots = ["packages/app/src", "packages/ui/src", "packages/session-ui/src", "packages/gui-plugins"]
const skipDir = new Set(["node_modules", "dist", ".turbo", "e2e", "storybook-static"])
const sourceFile = /\.(tsx?|jsx?)$/
const skipFile = /(\.test\.|\.spec\.|\.stories\.|\.d\.ts$)/
const iconSources = /packages\/ui\/src\/icons\/(catalog|phosphor-icons|brand-icons|icon-audit|connector-logos)\.ts$|\/icon\/additional-icons\.ts$/

function walk(dir: string, out: string[]) {
  for (const entry of readdirSync(dir)) {
    if (skipDir.has(entry)) continue
    const full = join(dir, entry)
    const stat = statSync(full)
    if (stat.isDirectory()) walk(full, out)
    else if (sourceFile.test(entry) && !skipFile.test(entry) && !iconSources.test(full)) out.push(full)
  }
}

const keyed = /\b(?:icon|iconName|name)\s*[=:]\s*\{?\s*(["'`])([a-z0-9-]+)\1/g
const iconTag = /<Icon\b[^>]*?\bname=\{([^}]*)\}/g
const literal = /(["'`])([a-z0-9-]+)\1/g

function scan(legacy: ReadonlySet<string>) {
  const files: string[] = []
  for (const root of roots) {
    try {
      walk(join(repo, root), files)
    } catch {}
  }
  const inUse: Record<string, string[]> = {}
  const add = (name: string, file: string) => {
    if (!legacy.has(name)) return
    const list = (inUse[name] ??= [])
    if (!list.includes(file)) list.push(file)
  }
  for (const file of files) {
    const text = readFileSync(file, "utf8")
    const rel = relative(repo, file)
    for (const m of text.matchAll(keyed)) add(m[2], rel)
    for (const m of text.matchAll(iconTag)) for (const l of m[1].matchAll(literal)) add(l[2], rel)
  }
  return inUse
}

describe("icon audit", () => {
  const legacy = new Set<string>(iconNames())
  const brand = new Set<string>(Object.keys(brandIcons))
  const list = migrationList as IconMigrationList

  test("repo icons in use satisfy the migration list", () => {
    const inUse = scan(legacy)
    const result = auditIcons({ inUse, list, legacyNames: legacy, brandNames: brand })
    console.log(
      `icon audit: pending=${result.pendingCount} inUse=${Object.keys(inUse).length} offenders=${result.offenders.length}`,
    )
    if (result.pendingCount > 0) console.log(`pending icons: ${result.pendingNames.join(", ")}`)
    expect(formatIconAudit(result)).toBe("")
    expect(result.pass).toBe(true)
  })

  test("fails for an unlisted legacy icon and names the file", () => {
    const r = auditIcons({
      inUse: { lock: ["a.tsx"] },
      list: {},
      legacyNames: new Set(["lock"]),
      brandNames: new Set(),
    })
    expect(r.pass).toBe(false)
    expect(r.offenders).toEqual([{ name: "lock", reason: "unlisted-legacy", files: ["a.tsx"] }])
  })

  test("fails for a migrated icon without a brand icon", () => {
    const r = auditIcons({
      inUse: {},
      list: { lock: { status: "migrated" }, x: { status: "pending" } },
      legacyNames: new Set(["lock"]),
      brandNames: new Set(),
    })
    expect(r.pass).toBe(false)
    expect(r.offenders.map((o) => o.name)).toEqual(["lock"])
  })

  test("passes with pending report", () => {
    const r = auditIcons({
      inUse: { lock: [], globe: [] },
      list: { lock: { status: "pending" }, globe: { status: "excluded" } },
      legacyNames: new Set(["lock", "globe"]),
      brandNames: new Set(),
    })
    expect(r).toMatchObject({ pass: true, pendingCount: 1, pendingNames: ["lock"] })
  })

  test("fails when nothing is pending but a non-excluded legacy icon remains", () => {
    const r = auditIcons({
      inUse: { lock: ["a.tsx"] },
      list: { lock: { status: "migrated" } },
      legacyNames: new Set(["lock"]),
      brandNames: new Set(),
    })
    expect(r.pendingCount).toBe(0)
    expect(r.legacyRemainsWithoutPending).toBe(true)
    expect(r.pass).toBe(false)
  })
})
