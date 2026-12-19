import { cn, NavPanel, Toaster } from "@bellucode/ui";
import { ArrowUpRight, Ellipsis, PanelLeft, PanelRight } from "lucide-solid";
import { useLocation, useNavigate } from "@solidjs/router";
import { createEffect, createSignal, on, onCleanup, onMount, Show, type ParentProps } from "solid-js";
import { matchShortcut } from "./logic/shortcuts";
import { navMotion, type NavMotion } from "./logic/nav-motion";
import { readCollapsed, writeCollapsed } from "./logic/storage";
import { focusHomeSearch, NavSidebar } from "./nav-sidebar";
import { SettingsNav } from "../settings/shell";
import { HeaderSlotProvider, useHeaderSlot } from "./header-slot";
import { DockProvider, RightDock, useDock } from "./right-dock";
import { createDockWidth, DockResizeHandle } from "./dock-resize";
import { ShellDataProvider } from "./shell-data";

const reducedMotion = () => globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;

/** True for Mod+Shift+B, the sidebar toggle. */
export function isSidebarShortcut(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): boolean {
  return matchShortcut(e, globalThis.navigator?.platform ?? "") === "sidebar";
}

const HEADER_ICON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

function ShellBody(props: ParentProps) {
  const slot = useHeaderSlot();
  const dock = useDock();
  const navigate = useNavigate();
  const location = useLocation();
  const dockWidth = createDockWidth();
  // A preview belongs to the page that opened it (e.g. a skill on Customize): leaving the page closes it.
  createEffect(
    on(
      () => location.pathname,
      () => {
        if (dock?.tool() === "preview") {
          dock.setTool(null);
          dock.setOpen(false);
        }
      },
      { defer: true },
    ),
  );
  // Restore the stored state without animating.
  const [motion, setMotion] = createSignal<NavMotion>({ phase: readCollapsed() ? "closed" : "open", attempt: 0 });
  let timeout: ReturnType<typeof setTimeout> | undefined;
  let panel: HTMLDivElement | undefined;
  let toggleButton: HTMLButtonElement | undefined;

  const run = (event: Parameters<typeof navMotion>[1]) => {
    const { state, effects } = navMotion(motion(), event);
    if (state === motion()) return;
    for (const effect of effects) {
      if (effect.type === "clear-timeout" && timeout) clearTimeout(timeout);
      if (effect.type === "start-timeout") {
        if (timeout) clearTimeout(timeout);
        timeout = setTimeout(() => run({ type: "timed-out", attempt: effect.attempt }), effect.ms);
      }
    }
    const closing = state.phase === "closing" || state.phase === "closed";
    if (closing && panel?.contains(document.activeElement)) queueMicrotask(() => toggleButton?.focus());
    setMotion(state);
    writeCollapsed(closing);
  };
  const toggle = () => run({ type: "toggle", reduced: reducedMotion() });

  onMount(() => {
    const onKey = (e: KeyboardEvent) => {
      const action = matchShortcut(e, navigator.platform);
      if (!action) return;
      e.preventDefault();
      if (action === "sidebar") toggle();
      else if (action === "home") navigate("/");
      else focusHomeSearch(navigate, location.pathname);
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => {
      window.removeEventListener("keydown", onKey);
      if (timeout) clearTimeout(timeout);
    });
  });

  return (
    <div data-shell class="flex h-screen bg-background text-foreground">
      <div ref={panel} class="contents">
        <NavPanel
          label="Sidebar"
          phase={motion().phase}
          attempt={motion().attempt}
          onLanded={(attempt) => run({ type: "landed", attempt })}
          class="border-e border-hairline bg-background"
        >
          <Show when={location.pathname.startsWith("/settings")} fallback={<NavSidebar onCollapse={toggle} />}>
            <SettingsNav />
          </Show>
        </NavPanel>
      </div>
      <main ref={dockWidth.bind} class="relative flex min-h-0 min-w-0 flex-1">
        <div class={cn("flex min-h-0 min-w-0 flex-1 flex-col", dock?.expanded() && "hidden")}>
          <header class="flex h-11 shrink-0 items-center gap-1 px-3">
            <Show when={motion().phase === "closed"}>
              <button
                ref={toggleButton}
                type="button"
                aria-label="Open sidebar"
                onClick={toggle}
                class={HEADER_ICON}
              >
                <PanelLeft size={16} />
              </button>
            </Show>
            <div class="flex min-w-0 items-center">{slot?.content()}</div>
            <span class="flex-1" />
            <button type="button" class="inline-flex h-7 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground">
              IDE <ArrowUpRight size={12} />
            </button>
            <button type="button" aria-label="More" class={HEADER_ICON}>
              <Ellipsis size={16} />
            </button>
            <Show when={!dock?.open()}>
              <button type="button" aria-label="Open tools" aria-expanded={false} class={HEADER_ICON} onClick={() => dock?.setOpen(true)}>
                <PanelRight size={16} />
              </button>
            </Show>
          </header>
          <div class="min-h-0 flex-1 overflow-y-auto">{props.children}</div>
        </div>
        <Show when={dock?.open()}>
          <Show when={!dock?.expanded()}>
            <DockResizeHandle width={dockWidth} />
          </Show>
          <RightDock class={dock?.expanded() ? "flex-1" : "w-[var(--dock-width,50%)] max-w-[calc(100%-360px)] min-w-80 shrink-0"} />
        </Show>
      </main>
      <Toaster />
    </div>
  );
}

/** Root layout: the collapsing navigation column and the routed screen in an inset panel. */
export function Shell(props: ParentProps) {
  return (
    <ShellDataProvider>
      <HeaderSlotProvider>
        <DockProvider>
          <ShellBody>{props.children}</ShellBody>
        </DockProvider>
      </HeaderSlotProvider>
    </ShellDataProvider>
  );
}
