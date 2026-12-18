import { Show, type JSX } from "solid-js"
import { cn } from "../lib/cn"
import { Kbd } from "./kbd"
export interface NavRowProps {
  href?: string
  label: string
  icon: JSX.Element
  current?: boolean
  pressed?: boolean
  shortcut?: string[]
  trailing?: JSX.Element
  indent?: boolean
  onClick?: () => void
  class?: string
}
const base =
  "group flex h-7 w-full items-center gap-2 rounded-md px-2 text-[13px] leading-4 text-muted-foreground " +
  "transition-colors duration-120 ease-in-out hover:bg-hover hover:text-foreground " +
  "focus-visible:bg-hover focus-visible:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
const active = "bg-selected text-foreground"
/** Navigation row: an anchor when href is set, else a button. */
export function NavRow(props: NavRowProps) {
  const cls = () => cn(base, props.indent && "ps-8", (props.current || props.pressed) && active, props.class)
  const content = (
    <>
      <span class="flex size-[18px] shrink-0 items-center justify-center">{props.icon}</span>
      <span class="min-w-0 flex-1 truncate text-start">{props.label}</span>
      <Show when={props.shortcut?.length}>
        <Kbd keys={props.shortcut!} class="opacity-0 transition-opacity duration-120 group-hover:opacity-100 group-focus-visible:opacity-100" />
      </Show>
      {props.trailing}
    </>
  )
  const keys = () => props.shortcut?.join("+") || undefined
  return (
    <Show
      when={props.href}
      fallback={
        <button type="button" class={cls()} aria-pressed={props.pressed} aria-keyshortcuts={keys()} onClick={() => props.onClick?.()}>
          {content}
        </button>
      }
    >
      <a
        href={props.href}
        data-nav={props.href}
        class={cls()}
        aria-current={props.current ? "page" : undefined}
        aria-keyshortcuts={keys()}
        onClick={() => props.onClick?.()}
      >
        {content}
      </a>
    </Show>
  )
}
