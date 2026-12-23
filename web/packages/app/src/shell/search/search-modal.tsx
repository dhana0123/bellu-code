import { cn, Dialog, DialogContent, DialogTitle, Kbd } from "@bellucode/ui";
import { useLocation, useNavigate } from "@solidjs/router";
import {
  AppWindow,
  ArrowLeft,
  ArrowRight,
  FileText,
  FolderOpen,
  Folder,
  House,
  LoaderCircle,
  Package,
  PanelLeft,
  ScanSearch,
  Search,
  Settings,
  ShieldAlert,
  SlidersHorizontal,
  SquarePen,
} from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, Show, type Accessor, type JSX } from "solid-js";
import { localSelection } from "../../projects/logic/selection";
import { writeHomeProject, writeSelection } from "../logic/storage";
import { compactAge } from "../logic/age";
import { sessionPath } from "../nav";
import { sessionIdOf, useDock } from "../right-dock";
import { useShellData } from "../shell-data";
import { focusHomeSearch } from "../nav-sidebar";
import { useSearch } from "./context";
import { createFileSearch, type FileFinder } from "./file-search";
import {
  buildResults,
  flatten,
  itemKey,
  LIMITS,
  moveActive,
  nextTab,
  splitPath,
  TAB_LABELS,
  tabsFor,
  type ActionItem,
  type Item,
  type ProjectItem,
  type SessionItem,
  type Tab,
} from "./logic";

const ACTION_ICONS: Record<string, (p: { size: number }) => JSX.Element> = {
  "new-session": SquarePen,
  projects: House,
  back: ArrowLeft,
  forward: ArrowRight,
  sidebar: PanelLeft,
  findings: ShieldAlert,
  scanners: ScanSearch,
  bom: Package,
  customize: SlidersHorizontal,
  settings: Settings,
  "open-folder": FolderOpen,
  "new-window": AppWindow,
};

const LISTBOX_ID = "search-results";
const optionId = (n: number) => `search-opt-${n}`;
const lastSegment = (dir: string | undefined) => dir?.split(/[/\\]/).filter(Boolean).pop() ?? "";

/** The Search modal: sessions, files of the open session, and shell actions. Opened through useSearch(). */
export function SearchModal(props: { client: FileFinder; actions: Accessor<readonly ActionItem[]>; mac: boolean }) {
  const search = useSearch();
  const data = useShellData();
  const dock = useDock();
  const navigate = useNavigate();
  const location = useLocation();
  const [query, setQuery] = createSignal("");
  const [tab, setTab] = createSignal<Tab>("all");
  const [active, setActive] = createSignal(0);
  let input: HTMLInputElement | undefined;
  let list: HTMLDivElement | undefined;
  const focusInput = () => input?.focus();
  search?.bindFocus(focusInput);

  const open = () => search?.isOpen() ?? false;
  // A fresh, empty search each time the modal opens.
  createEffect(
    on(open, (isOpen) => {
      if (!isOpen) return;
      setQuery("");
      setTab("all");
      setActive(0);
    }),
  );

  // Files are searched only inside a session, where there is a folder to look in.
  const currentSession = () => (open() ? sessionIdOf(location.pathname) : null);
  const tabs = () => tabsFor(currentSession() !== null);
  // Leaving the session while the Files tab is selected falls back to All.
  createEffect(() => {
    if (!tabs().includes(tab())) setTab("all");
  });
  const files = createFileSearch(props.client, currentSession, query, () => (tab() === "all" ? LIMITS.all : LIMITS.tab));

  const projects = createMemo<ProjectItem[]>(() =>
    data
      .projects()
      .filter((p) => !p.missing)
      .map((p) => ({ kind: "project", key: p.key, name: p.name, root: p.root, updated: p.lastActivity })),
  );

  const sessions = createMemo<SessionItem[]>(() => {
    const index = data.projectIndex();
    return data.sessions().map((s) => ({
      kind: "session",
      id: s.id,
      title: s.title?.trim() || "Untitled",
      project: index.get(s.project_id)?.name ?? lastSegment(s.directory),
      updated: s.time_updated,
    }));
  });

  const groups = createMemo(() =>
    buildResults({
      tab: tab(),
      query: query(),
      projects: projects(),
      sessions: sessions(),
      files: files(),
      actions: props.actions(),
    }),
  );
  const items = createMemo(() => flatten(groups()));
  // The first row becomes active whenever the rows change.
  createEffect(on(() => items().map(itemKey).join("\n"), () => setActive(items().length ? 0 : -1)));

  const scrollActive = () =>
    queueMicrotask(() => list?.querySelector(`#${optionId(active())}`)?.scrollIntoView?.({ block: "nearest" }));

  const choose = (item: Item | undefined) => {
    if (!item) return;
    // Close first so focus is not handed back to the old element after the action.
    search?.close();
    if (item.kind === "project") {
      // Like "New session in project": the Home composer opens with this project picked.
      writeSelection(localSelection(item.key));
      writeHomeProject(item.key);
      focusHomeSearch(navigate, location.pathname);
    } else if (item.kind === "session") navigate(sessionPath(item.id));
    else if (item.kind === "file") dock?.openFile(item.path);
    else item.run();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    const mod = props.mac ? e.metaKey : e.ctrlKey;
    if (mod && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
      e.preventDefault();
      setTab(nextTab(tab(), e.key === "ArrowRight" ? 1 : -1, tabs()));
      return;
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setActive(moveActive(active(), items().length, e.key === "ArrowDown" ? 1 : -1));
      scrollActive();
      return;
    }
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      choose(items()[active()]);
    }
  };

  const modKey = props.mac ? "⌘" : "Ctrl";

  return (
    <Dialog open={open()} onOpenChange={(v) => (v ? search?.open() : search?.close())}>
      <DialogContent
        data-search-modal
        onOpenAutoFocus={(e: Event) => {
          e.preventDefault();
          focusInput();
        }}
        class="mt-[15vh] max-w-[560px] gap-0 self-start overflow-hidden p-0 motion-reduce:animate-none"
      >
        <DialogTitle class="sr-only">Search</DialogTitle>
        <div class="flex h-11 items-center gap-2 px-3">
          <Search size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
          <input
            ref={input}
            data-search-input
            type="text"
            role="combobox"
            aria-expanded="true"
            aria-controls={LISTBOX_ID}
            aria-autocomplete="list"
            aria-activedescendant={active() >= 0 && items().length ? optionId(active()) : undefined}
            placeholder="Search sessions, files, and actions…"
            autocomplete="off"
            spellcheck={false}
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            onKeyDown={onKeyDown}
            class="h-full min-w-0 flex-1 bg-transparent text-[14px] leading-5 text-foreground outline-none placeholder:text-fg-faint"
          />
        </div>
        <div class="flex h-9 items-center gap-1 border-t border-hairline px-2">
          <div role="tablist" aria-label="Search in" class="flex items-center gap-1">
            <For each={tabs()}>
              {(t) => (
                <button
                  type="button"
                  role="tab"
                  data-search-tab={t}
                  aria-selected={tab() === t}
                  tabIndex={-1}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    setTab(t);
                    focusInput();
                  }}
                  class={cn(
                    "h-6 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:text-foreground",
                    tab() === t && "bg-selected text-foreground",
                  )}
                >
                  {TAB_LABELS[t]}
                </button>
              )}
            </For>
          </div>
          <span class="flex-1" />
          <Kbd keys={[modKey, "←", modKey, "→"]} />
        </div>
        <div
          ref={list}
          id={LISTBOX_ID}
          role="listbox"
          aria-label="Results"
          class="max-h-[400px] overflow-y-auto px-1.5 pb-1.5 scrollbar-none"
        >
          <Show
            when={groups().length > 0}
            fallback={
              <p data-search-empty class="px-2 py-6 text-center text-[13px] leading-4 text-muted-foreground">
                {query().trim() ? `No results for "${query().trim()}"` : "Nothing to show"}
              </p>
            }
          >
            <For each={groups()}>
              {(group) => (
                <div role="group" aria-label={group.label} data-search-group={group.key}>
                  <div class="flex h-7 items-center gap-1.5 px-2 pt-1 text-[12px] leading-4 text-muted-foreground">
                    {group.label}
                    <Show when={group.loading}>
                      <LoaderCircle size={12} class="animate-spin motion-reduce:animate-none" aria-label="Loading" />
                    </Show>
                  </div>
                  <Show when={group.message}>
                    <p data-search-message class="px-2 py-1.5 text-[13px] leading-4 text-fg-faint">
                      {group.message}
                    </p>
                  </Show>
                  <For each={group.items}>
                    {(item) => {
                      const n = () => items().indexOf(item);
                      const isActive = () => n() === active();
                      return (
                        <div
                          id={optionId(n())}
                          role="option"
                          aria-selected={isActive()}
                          data-search-item={itemKey(item)}
                          onMouseMove={() => !isActive() && setActive(n())}
                          onMouseDown={(e) => e.preventDefault()}
                          onClick={() => choose(item)}
                          class={cn(
                            "flex h-8 cursor-default items-center gap-2 rounded-md px-2 text-[13px] leading-4 text-foreground",
                            isActive() && "bg-selected",
                          )}
                        >
                          <Row item={item} now={data.now()} />
                        </div>
                      );
                    }}
                  </For>
                </div>
              )}
            </For>
          </Show>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function Row(props: { item: Item; now: number }) {
  const item = props.item;
  if (item.kind === "project") {
    return (
      <>
        <Folder size={14} class="shrink-0 text-icon-muted" aria-hidden="true" />
        <span class="shrink-0 truncate">{item.name}</span>
        <span class="min-w-0 flex-1 truncate text-[12px] text-fg-faint">{item.root}</span>
        <span class="w-8 shrink-0 text-end text-[12px] tabular-nums text-fg-faint">
          {item.updated > 0 ? compactAge(item.updated, props.now) : ""}
        </span>
      </>
    );
  }
  if (item.kind === "session") {
    return (
      <>
        <span class="flex size-4 shrink-0 items-center justify-center" aria-hidden="true">
          <span class="size-1.5 rounded-full bg-icon-muted" />
        </span>
        <span class="min-w-0 flex-1 truncate">{item.title}</span>
        <span class="max-w-32 shrink-0 truncate text-[12px] text-fg-faint">{item.project}</span>
        <span class="w-8 shrink-0 text-end text-[12px] tabular-nums text-fg-faint">{compactAge(item.updated, props.now)}</span>
      </>
    );
  }
  if (item.kind === "file") {
    const parts = splitPath(item.path);
    return (
      <>
        <FileText size={14} class="shrink-0 text-icon-muted" aria-hidden="true" />
        <span class="shrink-0 truncate">{parts.name}</span>
        <span class="min-w-0 flex-1 truncate text-[12px] text-fg-faint">{parts.folder}</span>
      </>
    );
  }
  const Icon = ACTION_ICONS[item.id] ?? Search;
  return (
    <>
      <span class="flex size-4 shrink-0 items-center justify-center text-icon-muted" aria-hidden="true">
        <Icon size={14} />
      </span>
      <span class="min-w-0 flex-1 truncate">{item.label}</span>
      <Show when={item.shortcut}>{(keys) => <Kbd keys={keys()} />}</Show>
    </>
  );
}
