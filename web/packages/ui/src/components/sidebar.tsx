import {
  createContext,
  createSignal,
  onCleanup,
  onMount,
  Show,
  splitProps,
  useContext,
  type Accessor,
  type JSX,
  type ParentProps,
} from "solid-js"
import { cn } from "../lib/cn"
import { Dialog, DialogContent, DialogTitle } from "./dialog"
import { Tooltip, TooltipContent, TooltipTrigger } from "./tooltip"
import { readCollapsed, toggleCollapsed, writeCollapsed } from "./sidebar-state"

const MOBILE_QUERY = "(max-width: 767px)"

type SidebarContextValue = {
  collapsed: Accessor<boolean>
  mobile: Accessor<boolean>
  drawerOpen: Accessor<boolean>
  setDrawerOpen: (open: boolean) => void
  toggle: () => void
}

const SidebarContext = createContext<SidebarContextValue>()

export function useSidebar(): SidebarContextValue {
  const ctx = useContext(SidebarContext)
  if (!ctx) throw new Error("useSidebar must be used inside SidebarProvider")
  return ctx
}

export function SidebarProvider(props: ParentProps<{ defaultCollapsed?: boolean }>) {
  const [collapsed, setCollapsed] = createSignal(props.defaultCollapsed ?? readCollapsed())
  const [mobile, setMobile] = createSignal(false)
  const [drawerOpen, setDrawerOpen] = createSignal(false)

  onMount(() => {
    const media = globalThis.matchMedia?.(MOBILE_QUERY)
    if (!media) return
    setMobile(media.matches)
    const onChange = (e: MediaQueryListEvent) => {
      setMobile(e.matches)
      if (!e.matches) setDrawerOpen(false)
    }
    media.addEventListener("change", onChange)
    onCleanup(() => media.removeEventListener("change", onChange))
  })

  const toggle = () => {
    if (mobile()) {
      setDrawerOpen((o) => !o)
      return
    }
    const next = toggleCollapsed(collapsed())
    setCollapsed(next)
    writeCollapsed(next)
  }

  return (
    <SidebarContext.Provider value={{ collapsed, mobile, drawerOpen, setDrawerOpen, toggle }}>
      {props.children}
    </SidebarContext.Provider>
  )
}

export function Sidebar(props: ParentProps<{ class?: string; "aria-label"?: string }>) {
  const ctx = useSidebar()
  const label = () => props["aria-label"] ?? "Sidebar"
  return (
    <Show
      when={ctx.mobile()}
      fallback={
        <aside
          data-collapsed={ctx.collapsed() ? "" : undefined}
          aria-label={label()}
          class={cn(
            "flex h-full shrink-0 flex-col gap-1 overflow-hidden border-r border-border bg-background p-2 transition-[width] duration-200",
            ctx.collapsed() ? "w-14" : "w-60",
            props.class,
          )}
        >
          {props.children}
        </aside>
      }
    >
      <Dialog open={ctx.drawerOpen()} onOpenChange={ctx.setDrawerOpen}>
        <DialogContent
          class={cn(
            "fixed inset-y-0 left-0 flex h-full w-60 max-w-[80vw] flex-col gap-1 rounded-none border-0 border-r border-border p-2",
            "data-[expanded]:slide-in-from-left data-[expanded]:duration-[240ms]",
            "data-[closed]:slide-out-to-left data-[closed]:duration-[240ms]",
            props.class,
          )}
        >
          <DialogTitle class="sr-only">{label()}</DialogTitle>
          <nav aria-label={label()} class="flex flex-col gap-1">
            {props.children}
          </nav>
        </DialogContent>
      </Dialog>
    </Show>
  )
}

export function SidebarTrigger(props: { class?: string; label?: string }) {
  const ctx = useSidebar()
  const label = () => props.label ?? "Toggle sidebar"
  return (
    <button
      type="button"
      aria-label={label()}
      aria-expanded={ctx.mobile() ? ctx.drawerOpen() : !ctx.collapsed()}
      onClick={ctx.toggle}
      class={cn(
        "inline-flex h-9 w-9 items-center justify-center rounded-md text-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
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

export function SidebarGroup(props: ParentProps<{ label?: string; class?: string }>) {
  const ctx = useSidebar()
  return (
    <div role="group" aria-label={props.label} class={cn("flex flex-col gap-1", props.class)}>
      <Show when={props.label && (!ctx.collapsed() || ctx.mobile())}>
        <div class="px-2 pt-2 text-xs font-medium text-muted-foreground">{props.label}</div>
      </Show>
      {props.children}
    </div>
  )
}

export type SidebarItemProps = {
  href: string
  label: string
  icon?: JSX.Element
  active?: boolean
  class?: string
  onClick?: JSX.EventHandler<HTMLAnchorElement, MouseEvent>
}

export function SidebarItem(props: SidebarItemProps) {
  const ctx = useSidebar()
  const [l] = splitProps(props, ["href", "label", "icon", "active", "class", "onClick"])
  const iconOnly = () => ctx.collapsed() && !ctx.mobile()
  const link = (triggerProps?: object) => (
    <a
      {...triggerProps}
      href={l.href}
      aria-current={l.active ? "page" : undefined}
      aria-label={iconOnly() ? l.label : undefined}
      onClick={(e) => {
        if (typeof l.onClick === "function") l.onClick(e)
        if (ctx.mobile()) ctx.setDrawerOpen(false)
      }}
      class={cn(
        "flex h-9 items-center gap-2 rounded-md px-2 text-sm text-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        l.active && "bg-accent font-medium text-accent-foreground",
        iconOnly() && "justify-center",
        l.class,
      )}
    >
      <span class="inline-flex size-5 shrink-0 items-center justify-center">{l.icon}</span>
      <Show when={!iconOnly()}>
        <span class="truncate">{l.label}</span>
      </Show>
    </a>
  )
  return (
    <Show when={iconOnly()} fallback={link()}>
      <Tooltip placement="right">
        <TooltipTrigger as="a" href={l.href} aria-current={l.active ? "page" : undefined} aria-label={l.label}
          class={cn(
            "flex h-9 items-center justify-center gap-2 rounded-md px-2 text-sm text-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
            l.active && "bg-accent font-medium text-accent-foreground",
            l.class,
          )}
          onClick={l.onClick}
        >
          <span class="inline-flex size-5 shrink-0 items-center justify-center">{l.icon}</span>
        </TooltipTrigger>
        <TooltipContent>{l.label}</TooltipContent>
      </Tooltip>
    </Show>
  )
}
