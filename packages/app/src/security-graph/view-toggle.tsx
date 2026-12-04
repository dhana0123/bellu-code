import { For } from "solid-js"
import { useLanguage } from "@/runtime/i18n/language"
import type { ViewKind } from "./view-storage"

const OPTIONS: readonly ViewKind[] = ["graph", "isometric"]

export function ViewToggle(props: { value: ViewKind; onChange: (v: ViewKind) => void }) {
  const language = useLanguage()
  const buttons: HTMLButtonElement[] = []

  const move = (from: number, step: number) => {
    const next = (from + step + OPTIONS.length) % OPTIONS.length
    buttons[next]?.focus()
  }

  const onKeyDown = (index: number) => (event: KeyboardEvent) => {
    if (event.key === "ArrowRight" || event.key === "ArrowDown") {
      event.preventDefault()
      move(index, 1)
    } else if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
      event.preventDefault()
      move(index, -1)
    }
  }

  return (
    <div role="group" aria-label={language.t("security.graph.view.label")} data-component="security-graph-view-toggle">
      <For each={OPTIONS}>
        {(kind, index) => (
          <button
            type="button"
            ref={(el) => (buttons[index()] = el)}
            data-slot="option"
            data-active={props.value === kind ? "true" : "false"}
            aria-pressed={props.value === kind}
            onClick={() => props.onChange(kind)}
            onKeyDown={onKeyDown(index())}
          >
            {language.t(kind === "graph" ? "security.graph.view.graph" : "security.graph.view.isometric")}
          </button>
        )}
      </For>
    </div>
  )
}
