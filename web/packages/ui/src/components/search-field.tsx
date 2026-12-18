import { Search, X } from "lucide-solid"
import { Show } from "solid-js"
import { cn } from "../lib/cn"

export interface SearchFieldProps {
  value: string
  placeholder: string
  expanded: boolean
  /** Id of the results listbox. */
  controls: string
  activeDescendant?: string
  "aria-label"?: string
  clearLabel?: string
  class?: string
  onInput: (v: string) => void
  onFocus: () => void
  onKeyDown: (e: KeyboardEvent) => void
  onClear: () => void
  ref?: (el: HTMLInputElement) => void
}

/** 36px search input with a magnifier, combobox ARIA and a clear button. */
export function SearchField(props: SearchFieldProps) {
  return (
    <div
      data-component="search-field"
      class={cn(
        "flex h-9 w-full items-center gap-2 rounded border border-hairline-strong ps-3 pe-2 py-1",
        "bg-layer-2/60 transition-colors duration-120 hover:bg-layer-2 focus-within:bg-layer-2",
        props.class,
      )}
    >
      <Search aria-hidden="true" class="size-4 shrink-0 text-icon-muted" />
      <input
        ref={(el) => props.ref?.(el)}
        type="text"
        role="combobox"
        aria-autocomplete="list"
        aria-haspopup="listbox"
        aria-expanded={props.expanded ? "true" : "false"}
        aria-controls={props.controls}
        aria-activedescendant={props.activeDescendant}
        aria-label={props["aria-label"] ?? props.placeholder}
        autocomplete="off"
        spellcheck={false}
        placeholder={props.placeholder}
        value={props.value}
        onInput={(e) => props.onInput(e.currentTarget.value)}
        onFocus={() => props.onFocus()}
        onKeyDown={(e) => props.onKeyDown(e)}
        class="min-w-0 flex-1 bg-transparent text-[13px] text-foreground outline-none placeholder:text-fg-faint"
      />
      <Show when={props.value.length > 0}>
        <button
          type="button"
          aria-label={props.clearLabel ?? "Clear search"}
          onClick={() => props.onClear()}
          class="inline-flex size-6 shrink-0 items-center justify-center rounded text-icon-muted hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <X aria-hidden="true" class="size-4" />
        </button>
      </Show>
    </div>
  )
}
