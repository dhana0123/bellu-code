import { Check, ChevronRight, Search } from "lucide-solid"
import { Show, splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

/*
 * Building blocks for floating menus (pickers, start menus, command lists).
 * They only use theme tokens, so every menu follows the active theme.
 * Put them inside PopoverContent (or any surface) to form a menu.
 */

/** Search row at the top of a menu panel. */
export function MenuPanelSearch(props: JSX.InputHTMLAttributes<HTMLInputElement> & { class?: string }) {
  const [l, rest] = splitProps(props, ["class"])
  return (
    <div class={cn("flex h-10 items-center gap-2 border-b border-hairline px-3", l.class)}>
      <Search size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
      <input
        type="text"
        class="min-w-0 flex-1 bg-transparent text-[13px] leading-5 text-foreground outline-none placeholder:text-fg-faint"
        {...rest}
      />
    </div>
  )
}

/** Labelled group of menu items. */
export function MenuPanelSection(props: { label?: string; children: JSX.Element; class?: string }) {
  return (
    <div role="group" aria-label={props.label} class={cn("flex flex-col py-1", props.class)}>
      <Show when={props.label}>
        <div class="flex h-7 items-center px-3 text-[12px] leading-4 text-muted-foreground">{props.label}</div>
      </Show>
      {props.children}
    </div>
  )
}

/** Thin divider between sections. */
export function MenuPanelSeparator(props: { class?: string }) {
  return <div role="separator" class={cn("mx-3 h-px bg-hairline", props.class)} />
}

export interface MenuPanelItemProps {
  icon?: JSX.Element
  label: string
  /** Secondary text after the label. */
  detail?: string
  /** Shows a check at the end. */
  selected?: boolean
  /** Shows a chevron at the end (opens a submenu). */
  submenu?: boolean
  disabled?: boolean
  onSelect?: () => void
  class?: string
}

/** One row in a menu panel. */
export function MenuPanelItem(props: MenuPanelItemProps) {
  return (
    <button
      type="button"
      role="menuitem"
      aria-checked={props.selected === undefined ? undefined : props.selected}
      aria-haspopup={props.submenu ? "menu" : undefined}
      disabled={props.disabled}
      onClick={() => props.onSelect?.()}
      class={cn(
        "mx-1 flex h-8 min-w-0 items-center gap-2.5 rounded-md px-2 text-start text-[13px] leading-5 text-foreground",
        "transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none",
        "disabled:pointer-events-none disabled:opacity-50",
        props.class,
      )}
    >
      <Show when={props.icon}>
        <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted">{props.icon}</span>
      </Show>
      <span class="min-w-0 flex-1 truncate">
        {props.label}
        <Show when={props.detail}>
          <span class="ms-2 text-muted-foreground">{props.detail}</span>
        </Show>
      </span>
      <Show when={props.selected}>
        <Check size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
      </Show>
      <Show when={props.submenu}>
        <ChevronRight size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
      </Show>
    </button>
  )
}
