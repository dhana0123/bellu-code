import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@bellucode/ui";
import { cn } from "@bellucode/ui";
import { ArrowLeft, ArrowRight, ChevronRight, House, Menu, PanelLeft, Search } from "lucide-solid";
import { createSignal, For, onMount, Show, type JSX } from "solid-js";
import { desktop, type MenuStyle, type NativeAction, type WebAction } from "../desktop";

const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

type Entry = { label: string; web?: WebAction; native?: NativeAction; hint?: string } | "-";

const mod = () => (desktop()?.platform === "darwin" ? "⌘" : "Ctrl+");

function menus(): { label: string; items: Entry[] }[] {
  const m = mod();
  return [
    {
      label: "File",
      items: [
        { label: "New Session", web: "new-session" },
        { label: "New Window", native: "new-window", hint: `${m}Shift+N` },
        "-",
        { label: "Open Folder…", web: "open-folder", hint: `${m}O` },
        "-",
        { label: "Settings…", web: "settings", hint: `${m},` },
        "-",
        { label: "Quit", native: "quit", hint: `${m}Q` },
      ],
    },
    {
      label: "Edit",
      items: [
        { label: "Undo", native: "undo", hint: `${m}Z` },
        { label: "Redo", native: "redo", hint: `${m}Shift+Z` },
        "-",
        { label: "Cut", native: "cut", hint: `${m}X` },
        { label: "Copy", native: "copy", hint: `${m}C` },
        { label: "Paste", native: "paste", hint: `${m}V` },
        { label: "Select All", native: "select-all", hint: `${m}A` },
      ],
    },
    {
      label: "View",
      items: [
        { label: "Toggle Sidebar", web: "toggle-sidebar", hint: `${m}Shift+B` },
        "-",
        { label: "Reload", native: "reload", hint: `${m}R` },
        { label: "Force Reload", native: "force-reload", hint: `${m}Shift+R` },
        "-",
        { label: "Actual Size", native: "zoom-reset", hint: `${m}0` },
        { label: "Zoom In", native: "zoom-in", hint: `${m}+` },
        { label: "Zoom Out", native: "zoom-out", hint: `${m}-` },
        "-",
        { label: "Toggle Full Screen", native: "fullscreen", hint: "F11" },

      ],
    },
    {
      label: "Help",
      items: [
        { label: "Documentation", native: "docs" },
        { label: "Open Logs", native: "logs" },
      ],
    },
  ];
}

/**
 * The window bar of the desktop app (Windows and Linux, modern style): the menu, then the sidebar, search, home,
 * back and forward buttons in one row. The sidebar leaves out its own tool row while this bar is shown.
 * A hairline under the bar matches the sidebar's edge. The OS draws the minimize, maximize and close buttons over
 * the right end, so that end is left free.
 */
export function WindowBar(props: { onWebAction: (action: WebAction) => void; onUseClassic: () => void; sidebarClosed: boolean; projectsActive?: boolean }): JSX.Element {
  const btn = `${ICON_BUTTON} [-webkit-app-region:no-drag]`;
  return (
    <div
      data-window-bar
      data-sidebar-closed={props.sidebarClosed ? "" : undefined}
      class="flex h-9 shrink-0 items-center gap-0.5 border-b border-hairline ps-2 pe-36 [-webkit-app-region:drag]"
    >
      <div class="[-webkit-app-region:no-drag]">
        <AppMenu onWebAction={props.onWebAction} onUseClassic={props.onUseClassic} />
      </div>
      <span aria-hidden="true" class="mx-1 h-4 w-px shrink-0 bg-hairline" />
      <button
        type="button"
        aria-label={props.sidebarClosed ? "Open sidebar" : "Collapse sidebar"}
        title={props.sidebarClosed ? "Open sidebar" : "Collapse sidebar"}
        class={btn}
        onClick={() => props.onWebAction("toggle-sidebar")}
      >
        <PanelLeft size={16} />
      </button>
      <button type="button" aria-label="Search" title="Search" class={btn} onClick={() => props.onWebAction("search")}>
        <Search size={16} />
      </button>
      <button
        type="button"
        aria-label="Projects"
        title="Projects"
        aria-current={props.projectsActive ? "page" : undefined}
        class={cn(btn, props.projectsActive && "bg-selected text-foreground")}
        onClick={() => props.onWebAction("home")}
      >
        <House size={16} />
      </button>
      <button type="button" aria-label="Back" title="Back" class={btn} onClick={() => props.onWebAction("back")}>
        <ArrowLeft size={16} />
      </button>
      <button type="button" aria-label="Forward" title="Forward" class={btn} onClick={() => props.onWebAction("forward")}>
        <ArrowRight size={16} />
      </button>
    </div>
  );
}

/** True when the page should draw the app menu itself: the desktop app on Windows or Linux in the modern style. */
export function createModernMenu() {
  const [style, setStyle] = createSignal<MenuStyle | null>(null);
  onMount(() => {
    const d = desktop();
    if (d && d.platform !== "darwin") void d.getMenuStyle().then(setStyle).catch(() => undefined);
  });
  return {
    visible: () => style() === "modern",
    // The app restarts to switch, because the title bar is fixed when a window is created.
    useClassic: () => void desktop()?.setMenuStyle("classic"),
  };
}

/** The hamburger menu of the desktop app: File, Edit, View and Help as sub-menus. */
export function AppMenu(props: { onWebAction: (action: WebAction) => void; onUseClassic: () => void }): JSX.Element {
  const run = (e: Entry) => {
    if (e === "-") return;
    if (e.web) props.onWebAction(e.web);
    else if (e.native) void desktop()?.runAction(e.native);
  };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label="Menu" title="Menu" class={ICON_BUTTON}>
        <Menu size={16} />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="min-w-48">
        <div class="px-2 pt-1.5 pb-1 text-[11px] font-medium text-muted-foreground">Bellu Code</div>
        <For each={menus()}>
          {(menu) => (
            <DropdownMenuSub overlap gutter={6} shift={-4}>
              <DropdownMenuSubTrigger>
                {menu.label}
                <ChevronRight size={14} class="text-icon-muted" />
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent class="min-w-52">
                <For each={menu.items}>
                  {(entry) => (
                    <Show when={entry !== "-"} fallback={<DropdownMenuSeparator />}>
                      <DropdownMenuItem onSelect={() => run(entry)} class="justify-between gap-6">
                        <span>{(entry as Exclude<Entry, "-">).label}</span>
                        <Show when={(entry as Exclude<Entry, "-">).hint}>
                          <span class="text-[11px] text-fg-faint">{(entry as Exclude<Entry, "-">).hint}</span>
                        </Show>
                      </DropdownMenuItem>
                    </Show>
                  )}
                </For>
                <Show when={menu.label === "View"}>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={props.onUseClassic}>Use Classic Menu Bar</DropdownMenuItem>
                </Show>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
