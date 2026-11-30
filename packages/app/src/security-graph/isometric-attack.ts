import type { GraphData, GraphNode } from "./model"

export type AttackRole = "entry" | "pivot" | "exploit" | "target"

export type AttackStep = {
  id: string
  role: AttackRole
  /** The node this step is reached from. An exploit is reached from its vulnerable component; the path then goes on
   * from the code that loads that component, not from the vulnerability. */
  from?: string
}

const SENSITIVE_KINDS = new Set<GraphNode["kind"]>(["cloud-resource", "data-model", "account"])

function neighbours(data: GraphData) {
  const map = new Map<string, string[]>()
  const add = (a: string, b: string) => map.set(a, [...(map.get(a) ?? []), b])
  for (const edge of data.edges) {
    add(edge.source, edge.target)
    add(edge.target, edge.source)
  }
  return map
}

/** Shortest path from `from` to `to` over undirected edges, avoiding `blocked`. Deterministic: neighbours in edge order. */
function shortest(next: Map<string, string[]>, from: string, to: string, blocked: ReadonlySet<string>) {
  if (from === to) return [from]
  const previous = new Map<string, string>([[from, from]])
  const queue = [from]
  while (queue.length) {
    const id = queue.shift()!
    for (const other of next.get(id) ?? []) {
      if (previous.has(other) || blocked.has(other)) continue
      previous.set(other, id)
      if (other === to) {
        const path = [to]
        while (path[0] !== from) path.unshift(previous.get(path[0])!)
        return path
      }
      queue.push(other)
    }
  }
  return undefined
}

/**
 * A sample attack path through the graph: from an internet-exposed node, through the component a vulnerability affects
 * (where the vulnerability is exploited), to sensitive data. Prefers the most important vulnerability, then the shortest
 * path. Pure and deterministic; returns undefined when the graph has no such path.
 */
export function findAttackPath(data: GraphData): AttackStep[] | undefined {
  const next = neighbours(data)
  const byId = new Map(data.nodes.map((node) => [node.id, node]))
  const entries = data.nodes.filter((node) => node.kind !== "vulnerability" && node.tags?.includes("internet-exposed"))
  const targets = data.nodes.filter((node) => SENSITIVE_KINDS.has(node.kind) && node.tags?.includes("pii"))
  const vulns = data.nodes
    .filter((node) => node.kind === "vulnerability")
    .sort((a, b) => b.importance - a.importance)
  let best: { steps: AttackStep[]; score: number } | undefined

  for (const vuln of vulns) {
    const blocked = new Set([vuln.id])
    for (const component of next.get(vuln.id) ?? []) {
      for (const entry of entries) {
        const head = shortest(next, entry.id, component, blocked)
        if (!head) continue
        for (const target of targets) {
          // After the exploit the attacker holds the code that loads the component, so the path goes on from there.
          const holder = head.length > 1 ? head[head.length - 2]! : component
          const tail = shortest(next, holder, target.id, new Set([...blocked, ...head.filter((id) => id !== holder)]))
          if (!tail || tail.length < 2) continue
          const steps: AttackStep[] = [
            ...head.map((id, i): AttackStep => ({ id, role: i === 0 ? "entry" : "pivot", from: head[i - 1] })),
            { id: vuln.id, role: "exploit", from: component },
            ...tail.slice(1).map((id, i): AttackStep => ({ id, role: "pivot", from: tail[i] })),
          ]
          steps[steps.length - 1] = { ...steps[steps.length - 1]!, role: "target" }
          const score = (1 - vuln.importance) * 100 + steps.length
          if (!best || score < best.score) best = { steps, score }
        }
      }
    }
    if (best) break
  }
  return best && best.steps.every((step) => byId.has(step.id)) ? best.steps : undefined
}
