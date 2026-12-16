import { createSignal, For, onCleanup, Show, type JSX } from "solid-js"

export interface MenuItem {
  id: string
  label: string
  disabled?: boolean
  onSelect: () => void
}

export interface MenuProps {
  /** Text of the trigger button. */
  label: JSX.Element
  items: readonly MenuItem[]
  "aria-label"?: string
}

export function Menu(props: MenuProps) {
  const [open, setOpen] = createSignal(false)
  let root: HTMLDivElement | undefined
  const onDocPointer = (e: Event) => {
    if (root && !root.contains(e.target as Node)) setOpen(false)
  }
  document.addEventListener("pointerdown", onDocPointer)
  onCleanup(() => document.removeEventListener("pointerdown", onDocPointer))

  const focusItem = (delta: number, from: HTMLElement) => {
    const nodes = Array.from(root?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])
    const i = nodes.indexOf(from)
    nodes[(i + delta + nodes.length) % nodes.length]?.focus()
  }

  return (
    <div ref={root} data-component="menu" style={{ position: "relative", display: "inline-block" }}>
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open()}
        aria-label={props["aria-label"]}
        onClick={() => setOpen(!open())}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            setOpen(true)
            queueMicrotask(() => root?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus())
          }
        }}
      >
        {props.label}
      </button>
      <Show when={open()}>
        <div
          role="menu"
          style={{
            "position": "absolute",
            "z-index": "10",
            "background": "var(--brand-paper)",
            "box-shadow": "var(--brand-elevation)",
            "border-radius": "var(--brand-radius, 4px)",
            "min-width": "160px",
          }}
        >
          <For each={props.items}>
            {(item) => (
              <button
                type="button"
                role="menuitem"
                disabled={item.disabled}
                onClick={() => {
                  setOpen(false)
                  item.onSelect()
                }}
                onKeyDown={(e) => {
                  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                    e.preventDefault()
                    focusItem(e.key === "ArrowDown" ? 1 : -1, e.currentTarget)
                  } else if (e.key === "Escape") setOpen(false)
                }}
                style={{
                  display: "block",
                  width: "100%",
                  "text-align": "left",
                  background: "transparent",
                  border: "none",
                  color: "var(--brand-text)",
                  padding: "6px 12px",
                  cursor: "pointer",
                }}
              >
                {item.label}
              </button>
            )}
          </For>
        </div>
      </Show>
    </div>
  )
}
