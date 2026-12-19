import type { ProjectInfo } from "@bellucode/client";
import {
  cn,
  MenuPanelItem,
  MenuPanelSearch,
  MenuPanelSection,
  MenuPanelSeparator,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@bellucode/ui";
import { ProjectIcon } from "../project-icon";
import { ChevronDown, ChevronRight, Folder, FolderOpen, FolderPlus } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, Match, onCleanup, Show, Switch } from "solid-js";
import { describeError } from "../../shell/errors";
import type { ProjectEntry } from "../../shell/logic/projects";
import { AddDialog } from "../add-dialog";
import { localSelection, type Selection, type Target } from "../logic/selection";
import { MissingNotice } from "../missing-notice";
import { NewDialog } from "../new-dialog";
import type { ProjectsStore } from "../store";
import { initialPickerState, pickerRows, reduce, type PickerEvent, type PickerState, type Row } from "./machine";
import { WorktreeStep } from "./worktree-step";

export const CHIP_CLASS =
  "inline-flex h-6 max-w-[260px] items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[expanded]:text-foreground";

const isMac = () => /mac/i.test(globalThis.navigator?.platform ?? "");
const modLabel = () => (isMac() ? "⌘O" : "Ctrl+O");

/** True for Mod+O: Meta on macOS, Ctrl elsewhere, no other modifier. */
function isAddShortcut(e: KeyboardEvent): boolean {
  const mod = isMac() ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  return mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "o";
}

function targetLabel(target: Target): string {
  if (target.kind === "new-worktree") return "New worktree";
  if (target.kind === "worktree") return target.directory.split("/").filter(Boolean).pop() ?? target.directory;
  return "";
}

/**
 * The "Run session in" chip and its popover. It only chooses a selection (project and target); the session is
 * created when the first prompt is sent. Server text (names, paths, errors) is rendered as text nodes.
 */
export function LocationPicker(props: {
  selection: Selection;
  projects: readonly ProjectEntry[];
  used: readonly string[];
  store: Pick<ProjectsStore, "add" | "update" | "close">;
  /** Called with every choice, including a project that was just added. */
  onSelect: (selection: Selection) => void;
}) {
  const [open, setOpen] = createSignal(false);
  const [state, setState] = createSignal<PickerState>(initialPickerState);
  const [adding, setAdding] = createSignal(false);
  const [creating, setCreating] = createSignal(false);
  const [error, setError] = createSignal<string>();
  const [busy, setBusy] = createSignal(false);
  const send = (e: PickerEvent) => setState((s) => reduce(s, e));

  const selected = createMemo(() => props.projects.find((p) => p.key === props.selection.projectId));
  const rows = createMemo(() => pickerRows(state(), props.projects, props.used));
  const drilled = createMemo(() => {
    const step = state().step;
    return step.kind === "worktrees" ? props.projects.find((p) => p.key === step.projectId) : undefined;
  });

  createEffect(() => {
    if (!open()) {
      send({ type: "reset" });
      setError(undefined);
    }
  });

  // Mod+O opens the Add project dialog while the picker is open.
  createEffect(() => {
    if (!open()) return;
    const onKey = (e: KeyboardEvent) => {
      if (!isAddShortcut(e)) return;
      e.preventDefault();
      openAdd();
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  const choose = (projectId: string, target: Target = { kind: "local-repo" }) => {
    props.onSelect({ location: "local", projectId, target });
    setOpen(false);
  };
  const openAdd = () => {
    setOpen(false);
    setAdding(true);
  };
  const openNew = () => {
    setOpen(false);
    setCreating(true);
  };
  const added = (project: ProjectInfo) => props.onSelect(localSelection(project.id));

  const addPath = async (path: string) => {
    if (busy()) return;
    setBusy(true);
    setError(undefined);
    try {
      const project = await props.store.add(path);
      added(project);
      setOpen(false);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };

  const label = () => {
    const name = selected()?.name ?? "Select project";
    const extra = targetLabel(props.selection.target);
    return extra ? `${name} · ${extra}` : name;
  };

  const ProjectRow = (p: { row: Extract<Row, { kind: "project" }> }) => (
    <div data-project={p.row.project.key} class="flex flex-col">
      <div class="flex items-center">
        <div class="min-w-0 flex-1">
          <MenuPanelItem
            icon={<ProjectIcon name={p.row.project.name} hue={p.row.project.hue} />}
            label={p.row.project.name}
            detail={p.row.project.root}
            selected={p.row.project.key === props.selection.projectId}
            disabled={p.row.disabled}
            onSelect={() => choose(p.row.project.key)}
          />
        </div>
        <Show when={p.row.canDrill}>
          <button
            type="button"
            aria-label={`Choose where in ${p.row.project.name}`}
            data-action="drill"
            onClick={() => send({ type: "drill", projectId: p.row.project.key })}
            class="me-1 flex size-6 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronRight size={15} />
          </button>
        </Show>
      </div>
      <Show when={p.row.project.missing}>
        <MissingNotice project={p.row.project} store={props.store} class="mx-2 mb-1" />
      </Show>
    </div>
  );

  return (
    <>
      <Popover open={open()} onOpenChange={setOpen} placement="bottom-start" gutter={6}>
        <PopoverTrigger class={CHIP_CLASS} data-slot="location-chip" aria-label="Run session in">
          <Folder size={12} class="shrink-0" />
          <span class="min-w-0 truncate">{label()}</span>
          <ChevronDown size={12} class="shrink-0" />
        </PopoverTrigger>
        <PopoverContent class="max-h-[420px] w-[340px] overflow-y-auto border border-hairline p-0" data-slot="location-picker">
          <Show
            when={drilled()}
            fallback={
              <>
                <PopoverTitle class="px-3 pt-2 text-[12px] leading-4 text-muted-foreground">Run session in</PopoverTitle>
                <MenuPanelSearch
                  placeholder="Search projects or enter ~/path…"
                  aria-label="Search projects or enter a path"
                  value={state().query}
                  onInput={(e) => send({ type: "query", value: e.currentTarget.value })}
                  autofocus
                />
                <MenuPanelSection label="This computer">
                  <For each={rows()}>
                    {(row) => (
                      <Switch>
                        <Match when={row.kind === "add-path" ? row : undefined}>
                          {(r) => (
                            <MenuPanelItem
                              icon={<FolderPlus size={15} />}
                              label={`Add ${r().path}`}
                              disabled={busy()}
                              onSelect={() => void addPath(r().path)}
                            />
                          )}
                        </Match>
                        <Match when={row.kind === "project" ? row : undefined}>{(r) => <ProjectRow row={r()} />}</Match>
                        <Match when={row.kind === "others" ? row : undefined}>
                          {(r) => (
                            <MenuPanelItem
                              icon={<ChevronRight size={15} class={cn(r().open && "rotate-90")} />}
                              label="Other projects"
                              detail={String(r().count)}
                              onSelect={() => send({ type: "toggleOthers" })}
                            />
                          )}
                        </Match>
                      </Switch>
                    )}
                  </For>
                </MenuPanelSection>
                <Show when={error()}>
                  <p role="alert" data-slot="picker-error" class="px-3 pb-2 text-[12px] leading-4 text-destructive">
                    {error()}
                  </p>
                </Show>
                <MenuPanelSeparator />
                <MenuPanelSection>
                  <MenuPanelItem icon={<FolderOpen size={15} />} label="Add project" detail={modLabel()} onSelect={openAdd} />
                  <MenuPanelItem icon={<FolderPlus size={15} />} label="New project" onSelect={openNew} />
                </MenuPanelSection>
              </>
            }
          >
            {(project) => (
              <WorktreeStep
                project={project()}
                selection={props.selection}
                onBack={() => send({ type: "back" })}
                onPick={(target) => choose(project().key, target)}
              />
            )}
          </Show>
        </PopoverContent>
      </Popover>
      <AddDialog open={adding()} store={props.store} onOpenChange={setAdding} onAdded={added} />
      <NewDialog open={creating()} store={props.store} onOpenChange={setCreating} onAdded={added} />
    </>
  );
}
