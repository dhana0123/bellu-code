import { cn, NavPanel, Toaster } from "@bellucode/ui";
import { ArrowUpRight, Ellipsis, PanelLeft, PanelRight } from "lucide-solid";
import { useLocation, useNavigate } from "@solidjs/router";
import { createComputed, createEffect, createSignal, on, onCleanup, onMount, Show, type ParentProps } from "solid-js";
import { matchShortcut } from "./logic/shortcuts";
import { navMotion, type NavMotion } from "./logic/nav-motion";
import { readCollapsed, writeCollapsed } from "./logic/storage";
import { NavSidebar } from "./nav-sidebar";
import { SearchProvider, useSearch } from "./search/context";
import { SearchModal } from "./search/search-modal";
import { searchActions } from "./search/actions";
import { useClient } from "../events/provider";
import { SettingsNav } from "../settings/shell";
import { rememberReturn } from "../settings/return-to";
import { HeaderSlotProvider, useHeaderSlot } from "./header-slot";
import { DockProvider, RightDock, sessionIdOf, useDock } from "./right-dock";
import { createDockWidth, DockResizeHandle } from "./dock-resize";
import { createShellOpenScan } from "../scanners/shell-open-scan";
import { ShellDataProvider, useShellData } from "./shell-data";
import { createModernMenu, WindowBar } from "./app-menu";
import { desktop, type WebAction } from "../desktop";

const reducedMotion = () => globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;

/** True for Mod+Shift+B, the sidebar toggle. */
export function isSidebarShortcut(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): boolean {
  return matchShortcut(e, globalThis.navigator?.platform ?? "") === "sidebar";
}

/** Routes whose top bar has no IDE, More or dock button; their content opens the dock itself. */
const BARE_HEADER = ["/security/findings", "/security/scanners", "/security/bom"];
const HEADER_ICON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

function ShellBody(props: ParentProps) {
  const slot = useHeaderSlot();
  const dock = useDock();
  const navigate = useNavigate();
  const location = useLocation();
  const dockWidth = createDockWidth();
  const shellData = useShellData();
  const appMenu = createModernMenu();
  const search = useSearch();
  const client = useClient();
  const mac = /mac/i.test(globalThis.navigator?.platform ?? "");
  // Pages whose top bar shows no IDE, More or dock button.
  const bare = () => BARE_HEADER.some((prefix) => location.pathname.startsWith(prefix));
  // A preview or page panel belongs to the page that opened it (e.g. a skill on Customize): leaving the page closes it.
  createEffect(
    on(
      () => location.pathname,
      () => {
        dock?.clearPanels();
        dock?.closeTool("preview");
        if (dock?.tool() === "preview" || dock?.tool() === "panel") {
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
  // Menu items that live in the page. Both the hamburger menu and the native menu bar end up here.
  const webAction = (action: WebAction) => {
    if (action === "new-session") navigate("/");
    else if (action === "home") navigate("/projects");
    else if (action === "settings") navigate("/settings/general");
    else if (action === "back") history.back();
    else if (action === "forward") history.forward();
    else if (action === "toggle-sidebar") toggle();
    else if (action === "search") search?.open();
    else if (action === "open-folder") {
      void desktop()
        ?.openDirectory()
        .then((path) => (path ? shellData.projectStore.add(path) : undefined))
        .catch(() => undefined);
    }
  };

  onMount(() => {
    const onKey = (e: KeyboardEvent) => {
      const action = matchShortcut(e, navigator.platform);
      if (!action) return;
      e.preventDefault();
      if (action === "sidebar") toggle();
      else if (action === "home") navigate("/projects");
      else search?.open();
    };
    window.addEventListener("keydown", onKey);
    const offWeb = desktop()?.onWebAction(webAction);
    onCleanup(() => {
      offWeb?.();
      window.removeEventListener("keydown", onKey);
      if (timeout) clearTimeout(timeout);
    });
  });

  return (
    <div data-shell class="flex h-screen flex-col overflow-hidden bg-background text-foreground">
      <Show when={appMenu.visible()}>
        <WindowBar onWebAction={webAction} onUseClassic={appMenu.useClassic} sidebarClosed={motion().phase === "closed"} projectsActive={location.pathname === "/projects"} />
      </Show>
      <div class="flex min-h-0 min-w-0 flex-1">
      <div ref={panel} class="contents">
        <NavPanel
          label="Sidebar"
          phase={motion().phase}
          attempt={motion().attempt}
          onLanded={(attempt) => run({ type: "landed", attempt })}
          class="border-e border-hairline bg-background"
        >
          <Show when={location.pathname.startsWith("/settings")} fallback={<NavSidebar onCollapse={toggle} hideToolRow={appMenu.visible()} />}>
            <SettingsNav />
          </Show>
        </NavPanel>
      </div>
      <main ref={dockWidth.bind} class="relative flex min-h-0 min-w-0 flex-1">
        <div class={cn("flex min-h-0 min-w-0 flex-1 flex-col", dock?.expanded() && "hidden")}>
          {/* On bare pages with the sidebar open the bar would be empty, so it is left out. */}
          <Show when={!bare() || motion().phase === "closed" || slot?.content()}>
          <header
            data-titlebar="main"
            data-sidebar-closed={motion().phase === "closed" ? "" : undefined}
            class="flex h-11 shrink-0 items-center gap-1 px-3"
          >
            <Show when={motion().phase === "closed" && !appMenu.visible()}>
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
            <Show when={!bare()}>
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
            </Show>
          </header>
          </Show>
          <div class="relative min-h-0 flex-1 overflow-y-auto [&:has(>[data-self-scroll])]:overflow-hidden">{props.children}</div>
        </div>
        <Show when={dock?.open()}>
          <Show when={!dock?.expanded()}>
            <DockResizeHandle width={dockWidth} />
          </Show>
          <RightDock class={dock?.expanded() ? "flex-1" : "w-[var(--dock-width,50%)] max-w-[calc(100%-360px)] min-w-80 shrink-0"} />
        </Show>
      </main>
      </div>
      <SearchModal
        client={client}
        mac={mac}
        actions={() => searchActions({ run: webAction, navigate, native: desktop() ? (a) => void desktop()?.runAction(a) : undefined, mac })}
      />
      <Toaster />
    </div>
  );
}

/** One open-scan hook for the whole shell, so each folder is asked at most once per session. */
const openScan = createShellOpenScan();

/** Root layout: the collapsing navigation column and the routed screen in an inset panel. */
export function Shell(props: ParentProps) {
  const location = useLocation();
  // Settings' Back button returns to the last screen outside Settings.
  createComputed(() => rememberReturn(location));
  // Every session has its own dock; screens outside a session share one.
  const dockScope = () => sessionIdOf(location.pathname) ?? "page";
  return (
    <ShellDataProvider openScan={openScan}>
      <HeaderSlotProvider>
        <DockProvider scope={dockScope}>
          <SearchProvider>
            <ShellBody>{props.children}</ShellBody>
          </SearchProvider>
        </DockProvider>
      </HeaderSlotProvider>
    </ShellDataProvider>
  );
}
