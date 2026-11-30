import type { EdgeKind, GraphData, NodeKind } from "./model"

// The only committed file that names dev-fixture.local.ts. The ternary is statically
// false in a production build, so the glob and the file never reach the bundle.
const modules = import.meta.env.DEV ? import.meta.glob<{ default: unknown }>("./dev-fixture.local.ts") : {}

const NODE_KINDS = new Set<string>([
  "api",
  "data-model",
  "dependency",
  "internal-dependency",
  "module",
  "framework",
  "service",
  "repository",
  "cloud-resource",
  "package",
  "vulnerability",
  "account",
] satisfies NodeKind[])

const EDGE_KINDS = new Set<string>([
  "uses",
  "contains",
  "runs_on",
  "on",
  "owned_by",
  "attached_to",
  "mounts",
  "depends_on",
  "resolves_to",
  "found_in",
  "affected_by",
  "same_as",
  "likely_same_as",
  "related",
] satisfies EdgeKind[])

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null
}

export function isGraphData(value: unknown): value is GraphData {
  if (!record(value)) return false
  const { nodes, edges } = value
  if (!Array.isArray(nodes) || !Array.isArray(edges)) return false
  const nodesOk = nodes.every(
    (node) =>
      record(node) && typeof node.id === "string" && typeof node.name === "string" && NODE_KINDS.has(node.kind as string),
  )
  if (!nodesOk) return false
  return edges.every(
    (edge) =>
      record(edge) &&
      typeof edge.source === "string" &&
      typeof edge.target === "string" &&
      EDGE_KINDS.has(edge.kind as string),
  )
}

/** Resolves the local fixture in a Dev_Build when the file exists and is valid, else undefined. */
export async function loadDevFixture(): Promise<GraphData | undefined> {
  if (!import.meta.env.DEV) return undefined
  const entry = Object.values(modules)[0]
  if (!entry) return undefined
  try {
    const mod = await entry()
    if (isGraphData(mod.default)) return mod.default
    console.warn("dev-fixture.local.ts: default export is not valid GraphData; using built-in graph")
    return undefined
  } catch (error) {
    console.warn("dev-fixture.local.ts failed to load; using built-in graph", error)
    return undefined
  }
}
