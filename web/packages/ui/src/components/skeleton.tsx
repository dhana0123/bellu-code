import { splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export function Skeleton(props: JSX.HTMLAttributes<HTMLDivElement> & { class?: string }) {
  const [local, rest] = splitProps(props, ["class"])
  return <div {...rest} data-component="skeleton" class={cn("animate-pulse rounded-md bg-muted", local.class)} />
}
