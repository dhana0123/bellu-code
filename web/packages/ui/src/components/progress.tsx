import { Show, splitProps, type JSX } from "solid-js"
import { cn } from "../lib/cn"

export interface ProgressProps extends Omit<JSX.HTMLAttributes<HTMLDivElement>, "children"> {
  /** Current value; omit (or pass undefined) for an indeterminate bar. */
  value?: number
  max?: number
  class?: string
}

export function Progress(props: ProgressProps) {
  const [local, rest] = splitProps(props, ["value", "max", "class"])
  const max = () => (local.max && local.max > 0 ? local.max : 100)
  const determinate = () => typeof local.value === "number" && Number.isFinite(local.value)
  const pct = () => Math.min(100, Math.max(0, ((local.value ?? 0) / max()) * 100))
  return (
    <div
      role="progressbar"
      data-slot="progress"
      data-state={determinate() ? "determinate" : "indeterminate"}
      aria-valuemin={0}
      aria-valuemax={max()}
      aria-valuenow={determinate() ? Math.min(max(), Math.max(0, local.value!)) : undefined}
      class={cn("relative h-2 w-full overflow-hidden rounded-full bg-primary/20", local.class)}
      {...rest}
    >
      <Show
        when={determinate()}
        fallback={<div data-slot="progress-indicator" class="progress-indeterminate h-full w-1/3 rounded-full bg-primary" />}
      >
        <div
          data-slot="progress-indicator"
          class="h-full rounded-full bg-primary transition-[width]"
          style={{ width: `${pct()}%` }}
        />
      </Show>
    </div>
  )
}
