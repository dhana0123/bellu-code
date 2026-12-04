/**
 * Icon audit (Requirements 16.10 to 16.14). Pure comparison of icons in use against the migration list.
 * Fails for in-use Legacy_Icons the list does not mark pending or excluded, and for entries marked migrated that still
 * resolve to a Legacy_Icon (no brand icon). Passes with a pending report otherwise, and fails when nothing is pending
 * but a non-excluded Legacy_Icon remains.
 */
export type IconMigrationStatus = "migrated" | "pending" | "excluded"
export type IconMigrationList = Record<string, { status: IconMigrationStatus }>

export type IconOffenderReason = "unlisted-legacy" | "migrated-still-legacy"
export type IconOffender = { name: string; reason: IconOffenderReason; files: string[] }

export type IconAuditInput = {
  /** Icon name -> files using it (empty array when unknown). */
  inUse: Record<string, readonly string[]>
  list: IconMigrationList
  legacyNames: ReadonlySet<string>
  brandNames: ReadonlySet<string>
}

export type IconAuditResult = {
  pass: boolean
  offenders: IconOffender[]
  pendingCount: number
  pendingNames: string[]
  /** True when pendingCount is 0 and a non-excluded Legacy_Icon remains (Requirement 16.14). */
  legacyRemainsWithoutPending: boolean
}

export function auditIcons(input: IconAuditInput): IconAuditResult {
  const { inUse, list, legacyNames, brandNames } = input
  const offenders = new Map<string, IconOffender>()
  const status = (name: string) => (Object.prototype.hasOwnProperty.call(list, name) ? list[name].status : undefined)
  const resolvesToBrand = (name: string) => status(name) === "migrated" && brandNames.has(name)

  for (const name of Object.keys(inUse)) {
    if (!legacyNames.has(name)) continue
    const s = status(name)
    if (s === "pending" || s === "excluded" || resolvesToBrand(name)) continue
    if (s === "migrated") continue // reported below as migrated-still-legacy
    offenders.set(name, { name, reason: "unlisted-legacy", files: [...(inUse[name] ?? [])] })
  }

  const pendingNames: string[] = []
  for (const name of Object.keys(list)) {
    const s = list[name].status
    if (s === "pending") pendingNames.push(name)
    if (s === "migrated" && !brandNames.has(name))
      offenders.set(name, { name, reason: "migrated-still-legacy", files: [...(inUse[name] ?? [])] })
  }
  pendingNames.sort()

  const legacyRemains = Object.keys(inUse).some(
    (name) => legacyNames.has(name) && status(name) !== "excluded" && !resolvesToBrand(name),
  )
  const legacyRemainsWithoutPending = pendingNames.length === 0 && legacyRemains
  const sorted = [...offenders.values()].sort((a, b) => a.name.localeCompare(b.name))
  return {
    pass: sorted.length === 0 && !legacyRemainsWithoutPending,
    offenders: sorted,
    pendingCount: pendingNames.length,
    pendingNames,
    legacyRemainsWithoutPending,
  }
}

export function formatIconAudit(result: IconAuditResult): string {
  const lines = result.offenders.map(
    (o) => `${o.name} (${o.reason})${o.files.length ? ` in ${o.files.join(", ")}` : ""}`,
  )
  if (result.legacyRemainsWithoutPending) lines.push("pending count is 0 but a non-excluded legacy icon remains")
  return lines.join("\n")
}
