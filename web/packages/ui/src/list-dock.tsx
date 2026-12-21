import { useSearchParams } from "@solidjs/router"
import { createSignal, onCleanup, onMount, Show, type JSX } from "solid-js"
import { Button } from "./components/button"
import { cn } from "./lib/cn"

/** Search parameter that holds the selected item id, so selection survives reload and back/forward. */
export const ITEM_PARAM = "item"
export const DOCK_WIDTH = 420
/** Viewport width (px) from which the dock sits beside the list; below it the dock is a drawer over the list. */
export const DOCK_BREAKPOINT = 1024
const WIDE_QUERY = `(min-width: ${DOCK_BREAKPOINT}px)`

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

/** True while the viewport is at least the dock breakpoint wide; true when the environment has no media queries. */
function useWide() {
  const media = globalThis.matchMedia?.(WIDE_QUERY)
  const [wide, setWide] = createSignal(media?.matches ?? true)
  onMount(() => {
    if (!media) return
    const onChange = () => setWide(media.matches)
    media.addEventListener("change", onChange)
    onCleanup(() => media.removeEventListener("change", onChange))
  })
  return wide
}

/**
 * List on the left, dock on the right. Below the breakpoint the dock is a drawer over the list.
 * Closing the dock (button or Escape inside it) clears the id and returns focus to the selected row,
 * which is the list element marked `aria-selected="true"` or `data-selected="true"`.
 */
export function ListDock(props: ListDockProps) {
  const { selected, select, close: clear } = useSelectedItem()
  const wide = useWide()
  let list: HTMLDivElement | undefined
  const close = () => {
    const row = list?.querySelector<HTMLElement>('[aria-selected="true"], [data-selected="true"]')
    clear()
    row?.focus()
  }
  return (
    <div data-component="list-dock" data-layout={wide() ? "side" : "drawer"} class="flex h-full min-h-0">
      <div ref={list} data-region="list" class="relative min-w-0 flex-1 overflow-auto">
        {props.list({
          // A getter keeps the list mounted when the selection changes, so rows keep their focus and scroll.
          get selected() {
            return selected()
          },
          select,
        })}
      </div>
      <Show when={selected()}>
        {(id) => (
          <aside
            data-region="dock"
            aria-label={props["aria-label"] ?? "Details"}
            onKeyDown={(e) => {
              if (e.key === "Escape" && !e.defaultPrevented) {
                e.preventDefault()
                close()
              }
            }}
            class={cn(
              "relative overflow-auto border-l border-hairline bg-layer-1",
              wide() ? "w-[420px] shrink-0" : "fixed inset-y-0 right-0 z-40 w-[min(100vw,420px)] shadow-lg",
            )}
          >
            <Button variant="ghost" size="icon" aria-label="Close details" class="absolute right-2 top-2 z-10" onClick={close}>
              ×
            </Button>
            {props.dock(id())}
          </aside>
        )}
      </Show>
    </div>
  )
}
