import { Badge, Button, cn, Input, ProjectTile } from "@bellucode/ui";
import { FolderPlus, Search } from "lucide-solid";
import { createMemo, createSignal, For, Show } from "solid-js";
import { AddDialog } from "../projects/add-dialog";
import { CloseProjectDialog } from "../projects/close-dialog";
import { EditProjectForm } from "../projects/edit-dialog";
import { MissingNotice } from "../projects/missing-notice";
import { AutoApproveRow } from "../permissions/auto-approve-row";
import type { ProjectEntry } from "../shell/logic/projects";
import { useShellData } from "../shell/shell-data";
import { SettingsGroup, SettingsPage } from "./ui";

/** Projects whose name or root contains the text, ignoring case. An empty query keeps all. */
export function filterProjects(projects: readonly ProjectEntry[], query: string): ProjectEntry[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...projects];
  return projects.filter((p) => p.name.toLowerCase().includes(q) || p.root.toLowerCase().includes(q));
}

const sessionsLabel = (n: number) => (n === 1 ? "1 session" : `${n} sessions`);

/** Settings → Projects: search, the list of projects, and the settings of the selected one. */
export function ProjectsPage() {
  const data = useShellData();
  const [query, setQuery] = createSignal("");
  const [selectedKey, setSelectedKey] = createSignal<string>();
  const [adding, setAdding] = createSignal(false);
  const [closing, setClosing] = createSignal<ProjectEntry>();
  const shown = createMemo(() => filterProjects(data.projects(), query()));
  const selected = () => {
    const key = selectedKey();
    return key === undefined ? undefined : data.projectIndex().get(key);
  };

  return (
    <SettingsPage id="projects" title="Projects" description="The folders sessions can run in.">
      <div class="flex items-center gap-2">
        <label class="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md border border-hairline bg-layer-1 px-2.5 focus-within:ring-2 focus-within:ring-ring">
          <Search size={13} class="shrink-0 text-icon-muted" />
          <Input
            aria-label="Search projects"
            data-slot="project-search"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            placeholder="Search projects"
            class="h-auto min-w-0 flex-1 border-0 bg-transparent p-0 shadow-none focus-visible:ring-0"
          />
        </label>
        <Button type="button" variant="outline" data-action="add-project" onClick={() => setAdding(true)}>
          <FolderPlus size={14} /> Add project
        </Button>
      </div>
      <SettingsGroup>
        <Show
          when={shown().length > 0}
          fallback={
            <p data-slot="projects-empty" class="px-3 py-4 text-[13px] leading-5 text-muted-foreground">
              No projects match
            </p>
          }
        >
          <ul data-slot="projects-list" class="flex flex-col divide-y divide-hairline">
            <For each={shown()}>
              {(project) => (
                <li>
                  <button
                    type="button"
                    data-project={project.key}
                    aria-pressed={selectedKey() === project.key}
                    onClick={() => setSelectedKey(project.key)}
                    class={cn(
                      "flex w-full items-center gap-3 px-3 py-2.5 text-start transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      selectedKey() === project.key && "bg-selected",
                    )}
                  >
                    <ProjectTile hue={project.hue} label={project.name} />
                    <span class="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span class="truncate text-[13px] leading-4 font-medium text-foreground">{project.name}</span>
                      <span class="truncate text-[12px] leading-4 text-muted-foreground">{project.root}</span>
                    </span>
                    <span class="flex shrink-0 items-center gap-1.5">
                      <Show when={project.git}>
                        <Badge variant="secondary" data-slot="git-tag">
                          git
                        </Badge>
                      </Show>
                      <Show when={project.missing}>
                        <Badge variant="destructive" data-slot="missing-badge">
                          Folder missing
                        </Badge>
                      </Show>
                      <span data-slot="session-count" class="text-[12px] leading-4 text-muted-foreground">
                        {sessionsLabel(project.sessionCount)}
                      </span>
                    </span>
                  </button>
                </li>
              )}
            </For>
          </ul>
        </Show>
      </SettingsGroup>
      <Show when={selected()?.key} keyed>
        {(key) => {
          const project = () => data.projectIndex().get(key);
          return (
            <Show when={project()}>
              {(p) => (
                <SettingsGroup label="Project settings">
                  <div data-slot="project-detail" data-project={key} class="flex flex-col gap-4 p-3">
                    <Show when={p().missing}>
                      <MissingNotice project={p()} store={data.projectStore} />
                    </Show>
                    <EditProjectForm
                      project={p()}
                      store={data.projectStore}
                      onDone={() => undefined}
                      onCancel={() => setSelectedKey(undefined)}
                    />
                    <AutoApproveRow projectId={key} />
                    <div class="flex flex-col items-start gap-1.5 border-t border-hairline pt-3">
                      <Button
                        type="button"
                        variant="outline"
                        data-action="close-project"
                        disabled={p().current}
                        onClick={() => setClosing(p())}
                      >
                        Close project
                      </Button>
                      <Show when={p().current}>
                        <p data-slot="close-reason" class="text-[12px] leading-4 text-muted-foreground">
                          The current project cannot be closed.
                        </p>
                      </Show>
                    </div>
                  </div>
                </SettingsGroup>
              )}
            </Show>
          );
        }}
      </Show>
      <AddDialog open={adding()} store={data.projectStore} onOpenChange={setAdding} onAdded={(project) => setSelectedKey(project.id)} />
      <CloseProjectDialog project={closing()} onClose={() => setClosing(undefined)} />
    </SettingsPage>
  );
}
