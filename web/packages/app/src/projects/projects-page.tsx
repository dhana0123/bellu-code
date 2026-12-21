import type { SessionInfo } from "@bellucode/client";
import { Button, cn } from "@bellucode/ui";
import { useNavigate } from "@solidjs/router";
import { FolderPlus, Plus, Search, SquarePen } from "lucide-solid";
import { createMemo, createSignal, For, Show } from "solid-js";
import { compactAge } from "../shell/logic/age";
import type { ProjectEntry } from "../shell/logic/projects";
import { writeHomeProject, writeSelection } from "../shell/logic/storage";
import { sessionPath } from "../shell/nav";
import { focusHomeSearch } from "../shell/nav-sidebar";
import { useShellData } from "../shell/shell-data";
import { AddDialog } from "./add-dialog";
import { CloseProjectDialog } from "./close-dialog";
import { EditProjectDialog } from "./edit-dialog";
import { localSelection } from "./logic/selection";
import { MissingNotice } from "./missing-notice";
import { NewDialog } from "./new-dialog";
import { ProjectIcon } from "./project-icon";
import { ProjectMenu } from "./project-menu";

export const SESSION_FILTERS = [
  { id: "all", label: "All" },
  { id: "running", label: "Running" },
  { id: "unread", label: "Unread" },
  { id: "week", label: "This week" },
] as const;
export type SessionFilter = (typeof SESSION_FILTERS)[number]["id"];
const WEEK = 7 * 24 * 3600 * 1000;

export interface ProjectSection {
  project: ProjectEntry;
  sessions: SessionInfo[];
  /** Sessions of the project before filtering */
  total: number;
}

/**
 * Projects with their sessions for the Projects page. A query matches a project's name or folder (all its
 * sessions are listed) or a session title (only matching sessions are listed). Filters keep sessions that are
 * running, unread (updated after the project's seen marker) or updated in the last week. With a query or a
 * filter, projects left without sessions are dropped unless the project itself matches the query.
 */
export function projectSections(
  projects: readonly ProjectEntry[],
  sessions: readonly SessionInfo[],
  query: string,
  filter: SessionFilter,
  seen: (projectId: string) => number,
  now: number,
): ProjectSection[] {
  const needle = query.trim().toLowerCase();
  const byProject = new Map<string, SessionInfo[]>();
  for (const s of sessions) {
    const list = byProject.get(s.project_id) ?? [];
    list.push(s);
    byProject.set(s.project_id, list);
  }
  const keep = (s: SessionInfo) =>
    filter === "running" ? !!s.busy : filter === "unread" ? s.time_updated > seen(s.project_id) : filter === "week" ? now - s.time_updated <= WEEK : true;
  const out: ProjectSection[] = [];
  for (const project of projects) {
    const all = [...(byProject.get(project.key) ?? [])].sort((a, b) => b.time_updated - a.time_updated || a.id.localeCompare(b.id));
    const projectHit = needle === "" || project.name.toLowerCase().includes(needle) || project.root.toLowerCase().includes(needle);
    const listed = all.filter((s) => keep(s) && (projectHit || (s.title ?? "").toLowerCase().includes(needle)));
    if (needle !== "" && !projectHit && listed.length === 0) continue;
    if (filter !== "all" && listed.length === 0 && !(needle !== "" && projectHit)) continue;
    out.push({ project, sessions: listed, total: all.length });
  }
  return out;
}

/** Every project with all its sessions: search, filters, and the project actions of the sidebar menu. */
export function ProjectsPage() {
  const data = useShellData();
  const navigate = useNavigate();
  const [query, setQuery] = createSignal("");
  const [filter, setFilter] = createSignal<SessionFilter>("all");
  const [adding, setAdding] = createSignal(false);
  const [creating, setCreating] = createSignal(false);
  const [editing, setEditing] = createSignal<ProjectEntry>();
  const [closing, setClosing] = createSignal<ProjectEntry>();
  const sections = createMemo(() =>
    projectSections(data.projects(), data.sessions(), query(), filter(), data.seenAt, data.now()),
  );
  const unreadSession = (s: SessionInfo) => s.time_updated > data.seenAt(s.project_id);
  const newSession = (project: ProjectEntry) => {
    writeSelection(localSelection(project.key));
    writeHomeProject(project.key);
    focusHomeSearch(navigate, "/projects");
  };

  return (
    <div data-page="projects" data-self-scroll class="h-full overflow-y-auto">
      <div class="mx-auto flex w-full max-w-3xl flex-col gap-4 px-6 py-8">
        <header class="flex items-center gap-2">
          <h1 class="min-w-0 flex-1 truncate text-[15px] font-semibold text-foreground">Projects</h1>
          <Button size="sm" variant="outline" data-action="add-project" onClick={() => setAdding(true)}>
            <FolderPlus size={13} /> Add project
          </Button>
          <Button size="sm" data-action="new-project" onClick={() => setCreating(true)}>
            <Plus size={13} /> New project
          </Button>
        </header>
        <label class="flex h-9 items-center gap-2 rounded-lg border border-hairline-strong bg-layer-2/60 px-3 transition-colors duration-120 focus-within:bg-layer-2">
          <Search size={15} class="shrink-0 text-icon-muted" aria-hidden="true" />
          <input
            aria-label="Search projects and sessions"
            placeholder="Search projects and sessions…"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            class="h-full min-w-0 flex-1 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
          />
        </label>
        <div role="tablist" aria-label="Filter sessions" class="flex items-center gap-1.5 overflow-x-auto scrollbar-none">
          <For each={SESSION_FILTERS}>
            {(f) => (
              <button
                type="button"
                role="tab"
                data-filter={f.id}
                aria-selected={filter() === f.id}
                onClick={() => setFilter(f.id)}
                class={cn(
                  "inline-flex h-7 shrink-0 items-center rounded-lg border px-2.5 text-[12px] leading-4 transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  filter() === f.id ? "border-hairline-strong bg-layer-3 text-foreground" : "border-hairline text-muted-foreground hover:bg-hover hover:text-foreground",
                )}
              >
                {f.label}
              </button>
            )}
          </For>
        </div>

        <Show
          when={sections().length > 0}
          fallback={
            <p data-slot="projects-empty" class="rounded-lg border border-hairline px-4 py-6 text-[13px] text-muted-foreground">
              {data.projects().length === 0 ? "No projects yet. Add a folder or create a new project." : "Nothing matches."}
            </p>
          }
        >
          <For each={sections()}>
            {(section) => {
              const p = () => section.project;
              return (
                <section data-project-section={p().key} aria-label={p().name} class="flex flex-col gap-1.5">
                  <div class="group/heading flex h-10 items-center gap-2.5 px-1">
                    <ProjectIcon name={p().name} hue={p().hue} size={20} />
                    <div class="flex min-w-0 flex-1 flex-col">
                      <span class="flex min-w-0 items-center gap-2">
                        <span class="truncate text-[13px] font-semibold text-foreground">{p().name}</span>
                        <Show when={p().git}>
                          <span data-slot="git-tag" class="shrink-0 rounded-md border border-hairline px-1.5 text-[11px] leading-4 text-muted-foreground">
                            git
                          </span>
                        </Show>
                        <Show when={data.unread(p().key) > 0}>
                          <span data-slot="unread" role="img" aria-label="Unread sessions" class="size-1.5 shrink-0 rounded-full bg-info" />
                        </Show>
                      </span>
                      <span class="truncate font-mono text-[11px] text-muted-foreground" title={p().root}>
                        {p().root}
                      </span>
                    </div>
                    <span class="shrink-0 text-[12px] tabular-nums text-muted-foreground">
                      {section.total} {section.total === 1 ? "session" : "sessions"}
                    </span>
                    <Button size="sm" variant="ghost" aria-label={`New session in ${p().name}`} disabled={p().missing} onClick={() => newSession(p())}>
                      <SquarePen size={13} />
                    </Button>
                    <ProjectMenu
                      project={p()}
                      onNewSession={() => newSession(p())}
                      onEdit={() => setEditing(p())}
                      onClearNotifications={() => data.markSeen(p().key)}
                      onClose={() => setClosing(p())}
                    />
                  </div>
                  <Show when={p().missing}>
                    <MissingNotice project={p()} store={data.projectStore} />
                  </Show>
                  <Show
                    when={section.sessions.length > 0}
                    fallback={
                      <p class="rounded-lg border border-dashed border-hairline px-3 py-2.5 text-[12px] text-muted-foreground">
                        {section.total === 0 ? "No sessions yet." : "No sessions match."}
                      </p>
                    }
                  >
                    <ul class="flex flex-col overflow-hidden rounded-lg border border-hairline bg-layer-1">
                      <For each={section.sessions}>
                        {(s) => (
                          <li class="border-b border-hairline last:border-b-0">
                            <a
                              href={sessionPath(s.id)}
                              data-session={s.id}
                              class="flex h-10 items-center gap-2.5 px-3 text-[13px] transition-colors duration-120 hover:bg-hover/50 focus-visible:bg-hover focus-visible:outline-none"
                            >
                              <span class="flex size-4 shrink-0 items-center justify-center">
                                <span class={cn("size-1.5 rounded-full", s.busy ? "animate-pulse bg-info" : "bg-icon-muted")} />
                              </span>
                              <span class="min-w-0 flex-1 truncate text-foreground">{s.title?.trim() || "Untitled"}</span>
                              <Show when={s.busy}>
                                <span class="shrink-0 text-[12px] text-info">Running</span>
                              </Show>
                              <Show when={!s.busy && unreadSession(s)}>
                                <span data-slot="session-unread" role="img" aria-label="Unread" class="size-1.5 shrink-0 rounded-full bg-info" />
                              </Show>
                              <span data-slot="age" class="shrink-0 text-[12px] tabular-nums text-fg-faint">
                                {compactAge(s.time_updated, data.now())}
                              </span>
                            </a>
                          </li>
                        )}
                      </For>
                    </ul>
                  </Show>
                </section>
              );
            }}
          </For>
        </Show>
      </div>
      <AddDialog open={adding()} store={data.projectStore} onOpenChange={setAdding} onAdded={() => undefined} />
      <NewDialog open={creating()} store={data.projectStore} onOpenChange={setCreating} onAdded={() => undefined} />
      <EditProjectDialog project={editing()} store={data.projectStore} onClose={() => setEditing(undefined)} />
      <CloseProjectDialog project={closing()} onClose={() => setClosing(undefined)} />
    </div>
  );
}
