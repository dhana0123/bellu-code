import type { SessionInfo } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { useLocation, useNavigate } from "@solidjs/router";
import {
  ArrowLeft,
  ArrowRight,
  ArrowUpDown,
  ChevronDown,
  FolderOpen,
  FolderPlus,
  House,
  Package,
  PanelLeft,
  ScanSearch,
  Search,
  Settings,
  Shield,
  ShieldAlert,
  SlidersHorizontal,
  SquarePen,
} from "lucide-solid";
import { createMemo, createSignal, For, Show, type JSX } from "solid-js";
import { compactAge } from "./logic/age";
import { securityOpen } from "./logic/security-group";
import { readSecurityOpen, writeSecurityOpen } from "./logic/storage";
import { SECURITY_NAV_ITEMS, sessionPath } from "./nav";
import { useShellData } from "./shell-data";

/** Event that asks the Home screen to focus its prompt. */
export const FOCUS_SEARCH_EVENT = "bellu:focus-search";

export function focusHomeSearch(navigate: (path: string) => void, pathname: string) {
  if (pathname !== "/") navigate("/");
  queueMicrotask(() => window.dispatchEvent(new Event(FOCUS_SEARCH_EVENT)));
}

const SECURITY_ICONS: Record<string, typeof Shield> = {
  "/security/scanners": ScanSearch,
  "/security/findings": ShieldAlert,
  "/security/bom": Package,
};
const SECURITY_ORDER = ["/security/scanners", "/security/findings", "/security/bom"];

const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring";
const ROW =
  "group flex h-7 w-full min-w-0 items-center gap-2 rounded-md px-2 text-start text-[13px] leading-4 text-muted-foreground " +
  "transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:bg-hover focus-visible:text-foreground focus-visible:outline-none";
const ROW_CURRENT = "bg-selected text-foreground";

function IconButton(props: { label: string; onClick?: () => void; children: JSX.Element; class?: string }) {
  return (
    <button type="button" aria-label={props.label} title={props.label} class={cn(ICON_BUTTON, props.class)} onClick={() => props.onClick?.()}>
      {props.children}
    </button>
  );
}

function NavLink(props: { href: string; label: string; icon: JSX.Element; current: boolean; indent?: boolean }) {
  return (
    <a
      href={props.href}
      data-nav={props.href}
      aria-current={props.current ? "page" : undefined}
      class={cn(ROW, props.indent && "ps-8", props.current && ROW_CURRENT)}
    >
      <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted group-hover:text-foreground">{props.icon}</span>
      <span class="min-w-0 flex-1 truncate">{props.label}</span>
    </a>
  );
}

/** Left column: tool row, primary links, repositories with their sessions, onboarding card and the account row. */
export function NavSidebar(props: { onCollapse: () => void }) {
  const location = useLocation();
  const navigate = useNavigate();
  const [storedOpen, setStoredOpen] = createSignal(readSecurityOpen());
  const open = () => securityOpen(storedOpen(), location.pathname);
  const at = (path: string) => location.pathname === path || location.pathname.startsWith(`${path}/`);
  const securityItems = SECURITY_ORDER.map((p) => SECURITY_NAV_ITEMS.find((i) => i.path === p)).filter((i) => i !== undefined);

  return (
    <div class="flex h-full min-h-0 flex-col">
      {/* Tool row */}
      <div class="flex h-9 shrink-0 items-center gap-0.5">
        <IconButton label="Collapse sidebar" onClick={() => props.onCollapse()}>
          <PanelLeft size={16} />
        </IconButton>
        <IconButton label="Search sessions" onClick={() => focusHomeSearch(navigate, location.pathname)}>
          <Search size={16} />
        </IconButton>
        <span class="flex-1" />
        <IconButton label="Back" onClick={() => history.back()}>
          <ArrowLeft size={16} />
        </IconButton>
        <IconButton label="Forward" onClick={() => history.forward()}>
          <ArrowRight size={16} />
        </IconButton>
      </div>

      {/* Primary links */}
      <nav aria-label="Main" class="mt-2 flex shrink-0 flex-col gap-0.5">
        <div data-nav="/" class="hidden" />
        <NavLink href="/new-session" label="New session" icon={<SquarePen size={15} />} current={location.pathname === "/" || at("/new-session")} />
        <button
          type="button"
          aria-expanded={open()}
          class={ROW}
          onClick={() => {
            const next = !open();
            setStoredOpen(next);
            writeSecurityOpen(next);
          }}
        >
          <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted group-hover:text-foreground">
            <Shield size={15} />
          </span>
          <span class="min-w-0 flex-1 truncate">Security</span>
          <ChevronDown size={14} class={cn("shrink-0 text-icon-muted transition-transform duration-150", !open() && "-rotate-90")} />
        </button>
        <Show when={open()}>
          <For each={securityItems}>
            {(item) => {
              const Glyph = SECURITY_ICONS[item.path] ?? Shield;
              return <NavLink href={item.path} label={item.label} icon={<Glyph size={15} />} current={at(item.path)} indent />;
            }}
          </For>
        </Show>
        <NavLink href="/settings/providers" label="Customize" icon={<SlidersHorizontal size={15} />} current={location.pathname === "/settings/providers"} />
      </nav>

      {/* Repositories */}
      <div class="mt-6 flex h-7 shrink-0 items-center gap-0.5 ps-2">
        <h2 class="min-w-0 flex-1 truncate text-[13px] leading-4 text-muted-foreground">Repositories</h2>
        <IconButton label="Sort repositories">
          <ArrowUpDown size={14} />
        </IconButton>
        <IconButton label="Add repository" onClick={() => navigate("/new-session")}>
          <FolderPlus size={14} />
        </IconButton>
      </div>
      <Repositories />

      {/* Footer */}
      <div class="mt-2 flex shrink-0 flex-col gap-2">
        <GettingStarted />
        <AccountRow />
      </div>
    </div>
  );
}

/** Sessions grouped by project, most recent project first. */
function Repositories() {
  const data = useShellData();
  const location = useLocation();
  const groups = createMemo(() => {
    const byProject = new Map<string, SessionInfo[]>();
    for (const s of data.sessions()) {
      const list = byProject.get(s.project_id) ?? [];
      list.push(s);
      byProject.set(s.project_id, list);
    }
    return data.projects().map((project) => ({ project, sessions: byProject.get(project.key) ?? [] }));
  });

  return (
    <div class="mt-1 flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pb-2">
      <Show
        when={groups().length > 0}
        fallback={
          <Show when={data.loaded()}>
            <p class="px-2 text-[13px] leading-4 text-fg-faint">No sessions yet</p>
          </Show>
        }
      >
        <For each={groups()}>
          {(group, index) => (
            <section class="flex flex-col gap-0.5" aria-label={group.project.name}>
              <div class={ROW}>
                <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted">
                  {index() === groups().length - 1 ? <House size={15} /> : <FolderOpen size={15} />}
                </span>
                <span class="min-w-0 flex-1 truncate">{group.project.name}</span>
              </div>
              <For each={group.sessions}>
                {(s) => {
                  const current = () => location.pathname === sessionPath(s.id);
                  return (
                    <a
                      href={sessionPath(s.id)}
                      data-nav={sessionPath(s.id)}
                      aria-current={current() ? "page" : undefined}
                      class={cn(ROW, current() && ROW_CURRENT)}
                    >
                      <span class="flex size-4 shrink-0 items-center justify-center">
                        <span class={cn("size-1.5 rounded-full", s.busy ? "bg-info" : "bg-icon-muted")} />
                      </span>
                      <span class="min-w-0 flex-1 truncate">{s.title?.trim() || "Untitled"}</span>
                      <span data-slot="age" class="shrink-0 text-[12px] leading-4 tabular-nums text-fg-faint">{compactAge(s.time_updated, data.now())}</span>
                    </a>
                  );
                }}
              </For>
            </section>
          )}
        </For>
      </Show>
    </div>
  );
}

/** Onboarding card above the account row. */
function GettingStarted() {
  const navigate = useNavigate();
  return (
    <div class="flex flex-col gap-2 rounded-lg border border-hairline bg-layer-1 p-2">
      <div class="flex items-center gap-2 px-1">
        <span class="min-w-0 flex-1 truncate text-[12px] leading-4 text-muted-foreground">Getting started</span>
        <span class="text-[12px] leading-4 tabular-nums text-muted-foreground">1/3</span>
        <svg viewBox="0 0 16 16" class="size-3.5 -rotate-90 text-icon-muted" aria-hidden="true">
          <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-opacity="0.3" stroke-width="2" />
          <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="2" stroke-dasharray="37.7" stroke-dashoffset="25.1" />
        </svg>
      </div>
      <button
        type="button"
        class="flex h-7 w-full items-center justify-center gap-2 rounded-md bg-layer-3 text-[13px] leading-4 font-medium text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        onClick={() => navigate("/settings/providers")}
      >
        Connect a provider
      </button>
    </div>
  );
}

/** Account row: avatar, name and settings. */
function AccountRow() {
  const navigate = useNavigate();
  return (
    <div class="flex h-9 items-center gap-2 px-1">
      <span class="flex size-6 shrink-0 items-center justify-center rounded-full bg-primary text-[10px] font-medium text-primary-foreground">BC</span>
      <span class="min-w-0 flex-1 truncate text-[13px] leading-4 text-foreground">Bellu Code</span>
      <span data-nav="/settings/general" class="contents">
        <IconButton label="Settings" onClick={() => navigate("/settings/general")}>
          <Settings size={16} />
        </IconButton>
      </span>
    </div>
  );
}
