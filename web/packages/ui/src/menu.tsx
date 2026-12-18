import { For, type JSX } from "solid-js"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./components/dropdown-menu"
import { cn } from "./lib/cn"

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
  class?: string
}

/** Legacy menu API, now built on the Kobalte dropdown menu. */
export function Menu(props: MenuProps) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={props["aria-label"]}
        class={cn("inline-flex items-center rounded-md px-3 py-1.5 text-sm hover:bg-accent", props.class)}
        data-component="menu"
      >
        {props.label}
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <For each={props.items}>
          {(item) => (
            <DropdownMenuItem disabled={item.disabled} onSelect={() => item.onSelect()}>
              {item.label}
            </DropdownMenuItem>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
