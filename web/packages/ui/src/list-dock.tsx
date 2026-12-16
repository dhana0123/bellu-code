import { useSearchParams } from "@solidjs/router"
import { Show, type JSX } from "solid-js"

/** Search parameter that holds the selected item id, so selection survives reload and back/forward. */
export const ITEM_PARAM = "item"
export const DOCK_WIDTH = 420

export interface ListDockProps {
  /** List region; receives the selected id and a selector. */
  list: (ctx: { selected: string | undefined; select: (id: string) => void }) => JSX.Element
  /** Dock region content for the selected id. */
  dock: (id: string) => JSX.Element
  "aria-label"?: string
}

/** Returns the selected id and setters backed by the `item` search parameter. */
export function useSelectedItem() {
  const [params, setParams] = useSearchParams()
  const raw = () => params[ITEM_PARAM]
  const selected = () => {
    const v = raw()
    return typeof v === "string" && v !== "" ? v : undefined
  }
  // Selecting pushes a history entry so back/forward walks through selections.
  const select = (id: string) => setParams({ [ITEM_PARAM]: id })
  const close = () => setParams({ [ITEM_PARAM]: undefined })
  return { selected, select, close }
}

export function ListDock(props: ListDockProps) {
  const { selected, select, close } = useSelectedItem()
  return (
    <div data-component="list-dock" style={{ display: "flex", height: "100%", "min-height": "0" }}>
      <div data-region="list" style={{ flex: "1 1 auto", "min-width": "0", overflow: "auto" }}>
        {props.list({ selected: selected(), select })}
      </div>
      <Show when={selected()}>
        {(id) => (
          <aside
            data-region="dock"
            aria-label={props["aria-label"] ?? "Details"}
            style={{
              "flex": `0 0 ${DOCK_WIDTH}px`,
              "width": `${DOCK_WIDTH}px`,
              "overflow": "auto",
              "border-left": "var(--brand-border-width, 1px) solid var(--brand-border-color)",
            }}
          >
            <button type="button" aria-label="Close details" onClick={close}>
              ×
            </button>
            {props.dock(id())}
          </aside>
        )}
      </Show>
    </div>
  )
}
