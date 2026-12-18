import { For } from "solid-js"
import { cn } from "../lib/cn"
export interface KbdProps {
  keys: readonly string[]
  class?: string
}
/** Shortcut hint. Hidden from assistive tech; the owning control carries aria-keyshortcuts. */
export function Kbd(props: KbdProps) {
  return (
    <span aria-hidden="true" data-kbd class={cn("inline-flex items-center gap-0.5 text-[11px] leading-4 text-fg-faint", props.class)}>
      <For each={props.keys}>{(k) => <span>{k}</span>}</For>
    </span>
  )
}
