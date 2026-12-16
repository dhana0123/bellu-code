import { For, type JSX } from "solid-js"

export interface TabItem {
  id: string
  label: string
}

export interface TabsProps {
  tabs: readonly TabItem[]
  value: string
  onChange: (id: string) => void
  "aria-label"?: string
  /** Panel content for the selected tab. */
  children?: JSX.Element
}

export function Tabs(props: TabsProps) {
  const move = (e: KeyboardEvent, index: number) => {
    const n = props.tabs.length
    let next = index
    if (e.key === "ArrowRight") next = (index + 1) % n
    else if (e.key === "ArrowLeft") next = (index - 1 + n) % n
    else if (e.key === "Home") next = 0
    else if (e.key === "End") next = n - 1
    else return
    e.preventDefault()
    props.onChange(props.tabs[next].id)
    const list = (e.currentTarget as HTMLElement).parentElement
    ;(list?.children[next] as HTMLElement | undefined)?.focus()
  }
  return (
    <div data-component="tabs">
      <div role="tablist" aria-label={props["aria-label"]} style={{ display: "flex", gap: "4px" }}>
        <For each={props.tabs}>
          {(tab, i) => (
            <button
              type="button"
              role="tab"
              id={`tab-${tab.id}`}
              aria-selected={props.value === tab.id}
              aria-controls={`tabpanel-${tab.id}`}
              tabIndex={props.value === tab.id ? 0 : -1}
              data-selected={props.value === tab.id ? "" : undefined}
              onClick={() => props.onChange(tab.id)}
              onKeyDown={(e) => move(e, i())}
              style={{
                "background": props.value === tab.id ? "var(--brand-active-bg)" : "transparent",
                "color": "var(--brand-text)",
                "border": "none",
                "padding": "6px 12px",
                "border-radius": "var(--brand-radius, 4px)",
                "cursor": "pointer",
              }}
            >
              {tab.label}
            </button>
          )}
        </For>
      </div>
      <div role="tabpanel" id={`tabpanel-${props.value}`} aria-labelledby={`tab-${props.value}`}>
        {props.children}
      </div>
    </div>
  )
}
