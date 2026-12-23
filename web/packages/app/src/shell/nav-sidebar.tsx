import { cn, DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@bellucode/ui";
import { useLocation, useNavigate } from "@solidjs/router";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  FolderPlus,
  House,
  ListFilter,
  LogIn,
  Package,
  PanelLeft,
  Plus,
  ScanSearch,
  Search,
  Settings,
  Shield,
  ShieldAlert,
  SlidersHorizontal,
  SquarePen,
  X,
} from "lucide-solid";
import { createScansApi, createRequester } from "@bellucode/client";
import { createEffect, createMemo, createSignal, For, on, onCleanup, Show, type JSX } from "solid-js";
import { createIntelState, type IntelState } from "../scanners/intel";
import { useSetupOptional } from "../setup/gate";
import type { SetupStatus, StepKey } from "../setup/logic";
import { CloseProjectDialog } from "../projects/close-dialog";
import { EditProjectDialog } from "../projects/edit-dialog";
import { localSelection } from "../projects/logic/selection";
import { MissingNotice } from "../projects/missing-notice";
import { ProjectMenu } from "../projects/project-menu";
import { compactAge } from "./logic/age";
import { projectGroups, readView, toggleIn, writeView, type ProjectView } from "./logic/project-view";
import { securityOpen } from "./logic/security-group";
import { readSecurityOpen, writeHomeProject, writeSecurityOpen, writeSelection } from "./logic/storage";
import { SECURITY_NAV_ITEMS, sessionPath } from "./nav";
import { UpdateBanner } from "./update-banner";
import type { ProjectEntry } from "./logic/projects";
import { ProjectIcon } from "../projects/project-icon";
import { useShellData, type ShellData } from "./shell-data";
import { useSearch } from "./search/context";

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
const SECURITY_ORDER = ["/security/scanners", "/security/bom"];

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
export function NavSidebar(props: { onCollapse: () => void; hideToolRow?: boolean }) {
  const location = useLocation();
  const navigate = useNavigate();
  const search = useSearch();
  const [storedOpen, setStoredOpen] = createSignal(readSecurityOpen());
  const open = () => securityOpen(storedOpen(), location.pathname);
  const at = (path: string) => location.pathname === path || location.pathname.startsWith(`${path}/`);
  const securityItems = SECURITY_ORDER.map((p) => SECURITY_NAV_ITEMS.find((i) => i.path === p)).filter((i) => i !== undefined);
  const data = useShellData();
  const [view, setViewSignal] = createSignal<ProjectView>(readView());
  const setView = (next: ProjectView) => {
    setViewSignal(next);
    writeView(next);
  };
  return (
    <div class="flex h-full min-h-0 flex-col">
      {/* Tool row. The desktop window bar carries these buttons when it is shown. */}
      <Show when={!props.hideToolRow}>
      <div data-titlebar="sidebar" class="flex h-9 shrink-0 items-center gap-0.5">
        <IconButton label="Collapse sidebar" onClick={() => props.onCollapse()}>
          <PanelLeft size={16} />
        </IconButton>
        <IconButton label="Search sessions" onClick={() => (search ? search.open() : focusHomeSearch(navigate, location.pathname))}>
          <Search size={16} />
        </IconButton>
        <IconButton label="Projects" onClick={() => navigate("/projects")}>
          <House size={16} />
        </IconButton>
        <span class="flex-1" />
        <IconButton label="Back" onClick={() => history.back()}>
          <ArrowLeft size={16} />
        </IconButton>
        <IconButton label="Forward" onClick={() => history.forward()}>
          <ArrowRight size={16} />
        </IconButton>
      </div>
      </Show>

      {/* Primary links */}
      <nav aria-label="Main" class={cn("flex shrink-0 flex-col gap-0.5", props.hideToolRow ? "mt-1" : "mt-2")}>
        {/* Home is the new-session screen: its composer starts a session on send. */}
        <NavLink href="/" label="New session" icon={<SquarePen size={15} />} current={location.pathname === "/"} />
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
        <NavLink href="/security/findings" label="Findings" icon={<ShieldAlert size={15} />} current={at("/security/findings")} />
        <NavLink href="/customize" label="Customize" icon={<SlidersHorizontal size={15} />} current={location.pathname === "/customize"} />
      </nav>

      {/* Repositories */}
      <div class="mt-6 flex h-7 shrink-0 items-center gap-0.5 ps-2">
        <h2 class="min-w-0 flex-1 truncate text-[13px] leading-4 text-muted-foreground">
          <a
            href="/projects"
            data-nav="/projects"
            title="See all projects and sessions"
            class={cn("rounded-md transition-colors duration-120 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", location.pathname === "/projects" && "text-foreground")}
          >
            Projects
          </a>
        </h2>
        <ProjectsMenu data={data} view={view()} onChange={setView} />
        <IconButton label="Add repository" onClick={() => navigate("/projects")}>
          <FolderPlus size={14} />
        </IconButton>
      </div>
      <Repositories view={view()} onChange={setView} />

      {/* Footer */}
      <div class="mt-2 flex shrink-0 flex-col gap-2">
        <UpdateBanner />
        <GettingStarted />
        <AccountRow />
      </div>
    </div>
  );
}

const MENU_ITEM = "flex items-center gap-2 text-[13px] leading-4";

/** Filter menu of the Repositories heading: ordering, which projects are listed, fold or unfold all. */
function ProjectsMenu(props: { data: ShellData; view: ProjectView; onChange: (view: ProjectView) => void }) {
  const tick = (on: boolean) => <Check size={13} class={cn("ms-auto shrink-0 text-foreground", !on && "invisible")} />;
  const set = (patch: Partial<ProjectView>) => props.onChange({ ...props.view, ...patch });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label="Filter repositories" title="Filter repositories" class={ICON_BUTTON}>
        <ListFilter size={14} />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="max-h-96 w-60 overflow-y-auto scrollbar-none">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Ordering</DropdownMenuLabel>
          <DropdownMenuItem data-order="recent" class={MENU_ITEM} closeOnSelect={false} onSelect={() => set({ order: "recent" })}>
            Most recent {tick(props.view.order === "recent")}
          </DropdownMenuItem>
          <DropdownMenuItem data-order="name" class={MENU_ITEM} closeOnSelect={false} onSelect={() => set({ order: "name" })}>
            Name {tick(props.view.order === "name")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuLabel>Show projects</DropdownMenuLabel>
          <For each={props.data.projects()} fallback={<p class="px-2 py-1.5 text-[12px] text-muted-foreground">No projects yet</p>}>
            {(project) => {
              const shown = () => !props.view.hidden.includes(project.key);
              return (
                <DropdownMenuItem
                  data-show-project={project.key}
                  class={MENU_ITEM}
                  closeOnSelect={false}
                  onSelect={() => set({ hidden: toggleIn(props.view.hidden, project.key, shown()) })}
                >
                  <span class="min-w-0 flex-1 truncate">{project.name}</span>
                  {tick(shown())}
                </DropdownMenuItem>
              );
            }}
          </For>
          <Show when={props.view.hidden.length > 0}>
            <DropdownMenuItem class={MENU_ITEM} closeOnSelect={false} onSelect={() => set({ hidden: [] })}>
              Show all
            </DropdownMenuItem>
          </Show>
        </DropdownMenuGroup>
        <Show when={props.view.hiddenSessions.length > 0}>
          <DropdownMenuSeparator />
          <DropdownMenuItem data-menu="show-closed" class={MENU_ITEM} onSelect={() => set({ hiddenSessions: [] })}>
            Show closed sessions
            <span class="ms-auto text-[12px] tabular-nums text-muted-foreground">{props.view.hiddenSessions.length}</span>
          </DropdownMenuItem>
        </Show>
        <DropdownMenuSeparator />
        <DropdownMenuItem class={MENU_ITEM} onSelect={() => set({ collapsed: [] })}>
          Expand all
        </DropdownMenuItem>
        <DropdownMenuItem class={MENU_ITEM} onSelect={() => set({ collapsed: props.data.projects().map((p) => p.key) })}>
          Collapse all
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The session id of a /session/:id path, else null. */
const currentSession = (pathname: string): string | null => /^\/session\/([^/]+)/.exec(pathname)?.[1] ?? null;

/**
 * Sessions grouped by project. Each project folds open and closed from its heading (the folder icon
 * turns into a chevron on hover); a folded project still shows the session that is open.
 */
function Repositories(props: { view: ProjectView; onChange: (view: ProjectView) => void }) {
  const data = useShellData();
  const location = useLocation();
  const groups = createMemo(() => projectGroups(data.projects(), data.sessions(), props.view, currentSession(location.pathname)));
  const navigate = useNavigate();
  const [editing, setEditing] = createSignal<ProjectEntry>();
  const [closing, setClosing] = createSignal<ProjectEntry>();
  const toggle = (key: string, collapse: boolean) => props.onChange({ ...props.view, collapsed: toggleIn(props.view.collapsed, key, collapse) });
  // Closing only hides the session in the sidebar; it stays on the Projects page and can be shown again from the filter menu.
  const closeSession = (id: string) => props.onChange({ ...props.view, hiddenSessions: toggleIn(props.view.hiddenSessions, id, true) });
  const newSession = (project: ProjectEntry) => {
    writeSelection(localSelection(project.key));
    writeHomeProject(project.key);
    focusHomeSearch(navigate, location.pathname);
  };

  return (
    // The list reaches into the sidebar's end padding (-me-3) so its scrollbar sits on the sidebar's edge; the
    // stable gutter plus pe-0.5 keeps the rows as wide as the rest of the sidebar.
    <div data-repositories class="-me-3 mt-1 flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pe-0.5 pb-2">
      <Show
        when={groups().length > 0}
        fallback={
          <Show when={data.loaded()}>
            <p class="px-2 text-[13px] leading-4 text-fg-faint">{data.projects().length > 0 ? "All projects are hidden" : "No projects yet"}</p>
          </Show>
        }
      >
        <For each={groups()}>
          {(group) => {
            return (
              <section data-project={group.project.key} class="flex flex-col gap-0.5" aria-label={group.project.name}>
                <div class="group/heading flex items-center gap-0.5">
                  <button
                    type="button"
                    data-project-toggle
                    aria-expanded={group.total > 0 ? !group.collapsed : undefined}
                    title={
                      group.total === 0
                        ? `New session in ${group.project.name}`
                        : group.collapsed
                          ? `Show sessions of ${group.project.name}`
                          : `Hide sessions of ${group.project.name}`
                    }
                    // A project with no sessions has nothing to fold, so it opens a new session in that project.
                    onClick={() => (group.total === 0 ? newSession(group.project) : toggle(group.project.key, !group.collapsed))}
                    class={cn(ROW, "flex-1")}
                  >
                    <span class="relative flex size-4 shrink-0 items-center justify-center text-icon-muted">
                      {/* The icon turns into the fold chevron on hover, only when there are sessions to fold. */}
                      <span class={cn("flex items-center justify-center", group.total > 0 && "group-hover:invisible group-focus-visible:invisible")}>
                        <ProjectIcon name={group.project.name} hue={group.project.hue} />
                      </span>
                      <Show when={group.total > 0}>
                        <ChevronRight
                          size={14}
                          aria-hidden="true"
                          class={cn(
                            "invisible absolute transition-transform duration-150 group-hover:visible group-focus-visible:visible",
                            !group.collapsed && "rotate-90",
                          )}
                        />
                      </Show>
                    </span>
                    <span class="min-w-0 flex-1 truncate">{group.project.name}</span>
                    <Show when={data.unread(group.project.key) > 0}>
                      <span data-slot="unread" role="img" aria-label="Unread sessions" class="size-1.5 shrink-0 rounded-full bg-info" />
                    </Show>
                    <Show when={group.collapsed && group.total > 0}>
                      <span data-slot="count" class="shrink-0 text-[12px] leading-4 tabular-nums text-fg-faint">{group.total}</span>
                    </Show>
                  </button>
                  <button
                    type="button"
                    data-project-new={group.project.key}
                    aria-label={`New session in ${group.project.name}`}
                    title="New session"
                    onClick={() => newSession(group.project)}
                    class={cn(
                      ICON_BUTTON,
                      "opacity-0 focus-visible:opacity-100 group-hover/heading:opacity-100 group-focus-within/heading:opacity-100",
                    )}
                  >
                    <Plus size={14} />
                  </button>
                  <ProjectMenu
                    project={group.project}
                    onNewSession={() => newSession(group.project)}
                    onEdit={() => setEditing(group.project)}
                    onClearNotifications={() => data.markSeen(group.project.key)}
                    onClose={() => setClosing(group.project)}
                  />
                </div>
                <Show when={group.project.missing}>
                  <MissingNotice project={group.project} store={data.projectStore} class="mx-2 w-auto" />
                </Show>
                <For each={group.sessions}>
                  {(s) => {
                    const current = () => location.pathname === sessionPath(s.id);
                    const title = () => s.title?.trim() || "Untitled";
                    return (
                      <div data-session-row={s.id} class="group/session relative">
                        <a
                          href={sessionPath(s.id)}
                          data-nav={sessionPath(s.id)}
                          aria-current={current() ? "page" : undefined}
                          class={cn(ROW, current() && ROW_CURRENT)}
                        >
                          <span class="flex size-4 shrink-0 items-center justify-center">
                            <span class={cn("size-1.5 rounded-full", s.busy ? "bg-info" : "bg-icon-muted")} />
                          </span>
                          <span class="min-w-0 flex-1 truncate">{title()}</span>
                          {/* The age gives way to the close button on hover. */}
                          <span
                            data-slot="age"
                            class="shrink-0 text-[12px] leading-4 tabular-nums text-fg-faint group-hover/session:invisible group-focus-within/session:invisible"
                          >
                            {compactAge(s.time_updated, data.now())}
                          </span>
                        </a>
                        <button
                          type="button"
                          data-session-close={s.id}
                          aria-label={`Close ${title()} from the sidebar`}
                          title="Close from sidebar"
                          onClick={() => closeSession(s.id)}
                          class={cn(
                            ICON_BUTTON,
                            "absolute end-0.5 top-1/2 size-6 -translate-y-1/2 opacity-0 focus-visible:opacity-100 group-hover/session:opacity-100",
                          )}
                        >
                          <X size={13} />
                        </button>
                      </div>
                    );
                  }}
                </For>
              </section>
            );
          }}
        </For>
      </Show>
      <EditProjectDialog project={editing()} store={data.projectStore} onClose={() => setEditing(undefined)} />
      <CloseProjectDialog project={closing()} onClose={() => setClosing(undefined)} />
    </div>
  );
}

const RING_LENGTH = 37.7;
const CARD_BUTTON =
  "flex h-7 w-full items-center justify-center gap-2 rounded-md bg-layer-3 text-[13px] leading-4 font-medium text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Subset of the Intel sign-in controller the card uses. */
export type CardIntel = Pick<ReturnType<typeof createIntelState>, "state" | "signIn" | "dispose">;

/** Steps the card offers. Bellu Intel sign-in lives in the account row, so the card leaves it out. */
export const CARD_STEPS = ["provider", "project"] as const;
/** Dasharray offset of the progress ring for `done` of `total` steps. */
export const ringOffset = (done: number, total: number = CARD_STEPS.length) => RING_LENGTH * (1 - done / total);

/** Next card step and how many card steps are done. */
export function cardState(status: SetupStatus | null): { next: StepKey | null; done: number } {
  if (!status) return { next: null, done: 0 };
  const checks = { provider: status.steps.provider, project: status.steps.project };
  const next = CARD_STEPS.find((k) => !checks[k]) ?? null;
  return { next, done: CARD_STEPS.filter((k) => checks[k]).length };
}
/**
 * Onboarding card above the account row. Shows the first unfinished setup step.
 * Hidden until the setup status is loaded, and once every step is done.
 */
export function GettingStarted(props: { onAddProject?: () => void }) {
  const navigate = useNavigate();
  const location = useLocation();
  const setup = useSetupOptional();
  const status = () => {
    const s = setup?.state();
    return s?.type === "ready" ? s.status : null;
  };
  const card = () => cardState(status());
  const visible = () => card().next !== null;
  const prog = () => ({ done: card().done, label: `${card().done} of ${CARD_STEPS.length}` });
  const step = () => card().next;
  createEffect(() => setup?.poll(visible()));
  onCleanup(() => setup?.poll(false));

  return (
    <Show when={visible()}>
      <div data-getting-started class="flex flex-col gap-2 rounded-lg border border-hairline bg-layer-1 p-2">
        <div class="flex items-center gap-2 px-1">
          <span class="min-w-0 flex-1 truncate text-[12px] leading-4 text-muted-foreground">Getting started</span>
          <span data-slot="progress" class="text-[12px] leading-4 tabular-nums text-muted-foreground">{prog().label}</span>
          <svg viewBox="0 0 16 16" class="size-3.5 -rotate-90 text-icon-muted" aria-hidden="true">
            <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-opacity="0.3" stroke-width="2" />
            <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="2" stroke-dasharray={String(RING_LENGTH)} stroke-dashoffset={String(ringOffset(prog().done))} />
          </svg>
        </div>
        <Show when={step() === "provider"}>
          <button type="button" data-step="provider" class={CARD_BUTTON} onClick={() => navigate("/settings/providers")}>
            Connect a provider
          </button>
        </Show>
        <Show when={step() === "project"}>
          <button
            type="button"
            data-step="project"
            class={CARD_BUTTON}
            onClick={() => (props.onAddProject ? props.onAddProject() : navigate("/projects"))}
          >
            Select a project
          </button>
        </Show>
      </div>
    </Show>
  );
}

/** Two characters for the avatar from an email's local part. */
export const emailInitials = (email: string): string => {
  const letters = email.split("@")[0]!.replace(/[^A-Za-z0-9]/g, "");
  return (letters.slice(0, 2) || "BC").toUpperCase();
};

/**
 * Account row. Signed in: avatar and the Bellu Intel email. Signed out: a Sign in button that starts the
 * Bellu Intel sign-in (popup, or a device code shown above the row when the popup is blocked).
 */
export function AccountRow(props: { createIntel?: () => CardIntel }) {
  const navigate = useNavigate();
  const setup = useSetupOptional();
  const email = () => {
    const s = setup?.state();
    if (s?.type !== "ready" || s.status.intel.state !== "connected") return undefined;
    return s.status.intel.email || undefined;
  };
  // Created on the first click, as in the Getting started card.
  const [intel, setIntel] = createSignal<CardIntel>();
  const intelState = (): IntelState => intel()?.state() ?? { type: "disconnected" };
  const signIn = () => {
    let ctl = intel();
    if (!ctl) {
      ctl = props.createIntel ? props.createIntel() : createIntelState(createScansApi(createRequester({ baseUrl: "" })));
      setIntel(ctl);
    }
    void ctl.signIn();
  };
  onCleanup(() => intel()?.dispose());
  // The email comes from the setup status, so refresh it once the sign-in completes.
  createEffect(on(() => intelState().type, (t) => t === "connected" && void setup?.refetch()));
  const device = () => {
    const s = intelState();
    return s.type === "device" ? s : null;
  };
  return (
    <div class="flex flex-col gap-1">
      <Show when={!email() && device()}>
        {(d) => (
          <div data-slot="device-code" class="flex flex-col gap-1 px-1 text-[12px] leading-4 text-muted-foreground">
            <span>
              Enter <span class="font-mono text-foreground">{d().userCode}</span> at
            </span>
            <a href={d().uri} target="_blank" rel="noreferrer" class="truncate text-foreground underline">
              {d().uri}
            </a>
          </div>
        )}
      </Show>
      <div class="flex h-9 items-center gap-2 px-1">
        <Show
          when={email()}
          fallback={
            <button
              type="button"
              data-slot="account-sign-in"
              disabled={intelState().type === "popup"}
              onClick={signIn}
              class="flex h-7 min-w-0 flex-1 items-center gap-2 rounded-md px-1 text-[13px] leading-4 text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60"
            >
              <span class="flex size-6 shrink-0 items-center justify-center rounded-full border border-hairline text-icon-muted">
                <LogIn size={13} />
              </span>
              <span class="truncate">{intelState().type === "popup" ? "Signing in…" : "Sign in"}</span>
            </button>
          }
        >
          {(mail) => (
            <>
              <span class="flex size-6 shrink-0 items-center justify-center rounded-full bg-primary text-[10px] font-medium text-primary-foreground">
                {emailInitials(mail())}
              </span>
              <span data-slot="account-name" title={mail()} class="min-w-0 flex-1 truncate text-[13px] leading-4 text-foreground">
                {mail()}
              </span>
            </>
          )}
        </Show>
        <span data-nav="/settings/general" class="contents">
          <IconButton label="Settings" onClick={() => navigate("/settings/general")}>
            <Settings size={16} />
          </IconButton>
        </span>
      </div>
    </div>
  );
}
