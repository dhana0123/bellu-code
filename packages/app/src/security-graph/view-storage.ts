import { Schema } from "effect"
import { Persistence } from "@/runtime/persistence/schema"
import { Persist, persisted } from "@/runtime/persistence/storage"

export type ViewKind = "graph" | "isometric"

const ViewSchema = Persistence.struct({
  view: Persistence.fallback(Schema.Literals(["graph", "isometric"]), () => "graph" as const),
})

/** The last selected graph view, restored on the next visit. Unknown or missing values fall back to "graph". */
export function createViewStorage() {
  return persisted(Persist.global("security-graph.view"), ViewSchema, { view: "graph" as ViewKind })
}
