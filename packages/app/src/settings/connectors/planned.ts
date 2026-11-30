import type { Connectors } from "@bellucode/schema/connectors"
import type { ConnectorCard } from "./machine"

/** Connectors planned but not yet in the backend catalog. They show as "Coming soon" cards and cannot be connected. */
const PLANNED: readonly (readonly [id: string, name: string])[] = []

/**
 * Sources hidden from the Sources page. Bellu Code scans the project the coding agent works in, so the Git hosting
 * sources are not offered for now. The daemon still serves them; remove an id here to show it again.
 */
const HIDDEN: ReadonlySet<string> = new Set(["github", "gitlab", "bitbucket"])

/**
 * Catalog cards first (live ones before the catalog's own coming-soon ones), then the planned connectors the catalog
 * does not list. A catalog entry always wins over a planned one with the same id.
 */
export function withPlannedCards(cards: readonly ConnectorCard[]): readonly ConnectorCard[] {
  const planned = PLANNED.filter(([id]) => !cards.some((card) => card.manifest.id === id)).map(
    ([id, name]): ConnectorCard => ({
      manifest: {
        id: id as Connectors.ConnectorID,
        version: "0",
        name,
        icon: id,
        auth_methods: [],
        permissions: [],
        operations: [],
        egress: [],
        entities: [],
      },
      connections: [],
      state: "coming-soon",
    }),
  )
  const shown = cards.filter((card) => !HIDDEN.has(card.manifest.id))
  return [
    ...shown.filter((card) => card.state !== "coming-soon"),
    ...shown.filter((card) => card.state === "coming-soon"),
    ...planned,
  ]
}
