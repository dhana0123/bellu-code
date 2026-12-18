import { type JSX } from "solid-js"
import { cn } from "../lib/cn"

export type NavPanelPhase = "open" | "opening" | "closing" | "closed"

export interface NavPanelProps {
  phase: NavPanelPhase
  onLanded: (attempt: number) => void
  attempt: number
  label: string
  children: JSX.Element
  class?: string
}

/** Docked 240px column. Width animates 240 <-> 0; the contents stay pinned at 240 so they never reflow. */
export function NavPanel(props: NavPanelProps) {
  const closed = () => props.phase === "closed"
  const wide = () => props.phase === "open" || props.phase === "opening"
  return (
    <aside
      data-slot="nav-panel"
      data-state={props.phase}
      aria-label={props.label}
      onTransitionEnd={(e) => {
        if (e.target === e.currentTarget && e.propertyName === "width") props.onLanded(props.attempt)
      }}
      class={cn(
        "h-full shrink-0 overflow-hidden bg-canvas transition-[width] duration-[210ms] ease-[cubic-bezier(.22,1,.36,1)]",
        wide() ? "w-60" : "w-0",
        props.class,
      )}
    >
      <div
        data-slot="nav-panel-content"
        {...({ "attr:inert": closed() ? "" : undefined } as JSX.HTMLAttributes<HTMLDivElement>)}
        class={cn(
          "flex h-full w-60 flex-col px-3 pt-2 pb-3",
          "transition-opacity duration-[30ms]",
          "data-[state=open]:opacity-100 data-[state=opening]:opacity-100",
          "data-[state=closing]:opacity-0 data-[state=closing]:delay-[180ms]",
          "data-[state=closed]:opacity-0 data-[state=closed]:[content-visibility:hidden]",
        )}
        data-state={props.phase}
      >
        {props.children}
      </div>
    </aside>
  )
}

export interface CollapsedToggleProps {
  onToggle: () => void
  onPointerEnter: () => void
  onPointerLeave: () => void
  label?: string
  class?: string
}

/** Button shown at the top/start corner while the Nav_Panel is closed. */
export function CollapsedToggle(props: CollapsedToggleProps) {
  return (
    <button
      type="button"
      data-slot="collapsed-toggle"
      aria-label={props.label ?? "Open sidebar"}
      onClick={() => props.onToggle()}
      onPointerEnter={() => props.onPointerEnter()}
      onPointerLeave={() => props.onPointerLeave()}
      class={cn(
        "absolute top-[18px] start-[18px] z-10 inline-flex size-7 items-center justify-center rounded-md text-foreground transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        props.class,
      )}
    >
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
        <rect x="3" y="4" width="18" height="16" rx="2" />
        <path d="M9 4v16" />
      </svg>
    </button>
  )
}
