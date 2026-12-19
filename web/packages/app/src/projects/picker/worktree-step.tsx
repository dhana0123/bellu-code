import type { Worktree } from "@bellucode/client";
import { MenuPanelItem, MenuPanelSection } from "@bellucode/ui";
import { ArrowLeft, Folder, GitBranch, GitFork } from "lucide-solid";
import { createSignal, For, onMount, Show } from "solid-js";
import { useClient } from "../../events/provider";
import { describeError } from "../../shell/errors";
import type { ProjectEntry } from "../../shell/logic/projects";
import type { Selection, Target } from "../logic/selection";

/**
 * Second step of the location picker: where in a git project the session runs. Offers the local repository,
 * a new worktree and each existing worktree. A failed `worktree.list` shows its message and still offers the
 * local repository. Server text is rendered as text nodes.
 */
export function WorktreeStep(props: {
  project: Pick<ProjectEntry, "key" | "name">;
  selection: Selection;
  onPick: (target: Target) => void;
  onBack: () => void;
}) {
  const client = useClient();
  const [trees, setTrees] = createSignal<readonly Worktree[]>([]);
  const [error, setError] = createSignal<string>();
  const [loading, setLoading] = createSignal(true);

  onMount(async () => {
    try {
      const api = (client as Partial<typeof client>).worktree;
      if (!api) return;
      const result = await api.list({ project: props.project.key });
      setTrees(result.data ?? []);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setLoading(false);
    }
  });

  const current = (): Target | undefined => (props.selection.projectId === props.project.key ? props.selection.target : undefined);
  const base = (path: string) => path.split("/").filter(Boolean).pop() ?? path;

  return (
    <div data-slot="worktree-step" class="flex flex-col">
      <div class="flex h-10 items-center gap-2 border-b border-hairline px-2">
        <button
          type="button"
          aria-label="Back to projects"
          data-action="back"
          onClick={props.onBack}
          class="flex size-6 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ArrowLeft size={15} />
        </button>
        <span class="min-w-0 flex-1 truncate text-[13px] leading-5 text-foreground">{props.project.name}</span>
      </div>
      <MenuPanelSection>
        <MenuPanelItem
          icon={<Folder size={15} />}
          label="Local repository"
          selected={current()?.kind === "local-repo"}
          onSelect={() => props.onPick({ kind: "local-repo" })}
        />
        <MenuPanelItem
          icon={<GitFork size={15} />}
          label="New worktree"
          selected={current()?.kind === "new-worktree"}
          onSelect={() => props.onPick({ kind: "new-worktree" })}
        />
        <For each={trees()}>
          {(tree) => (
            <MenuPanelItem
              icon={<GitBranch size={15} />}
              label={tree.branch || base(tree.directory)}
              detail={tree.branch ? base(tree.directory) : undefined}
              selected={(() => {
                const target = current();
                return target?.kind === "worktree" && target.directory === tree.directory;
              })()}
              onSelect={() => props.onPick({ kind: "worktree", directory: tree.directory })}
            />
          )}
        </For>
      </MenuPanelSection>
      <Show when={loading()}>
        <p class="px-3 pb-2 text-[12px] leading-4 text-muted-foreground">Loading worktrees…</p>
      </Show>
      <Show when={error()}>
        <p role="alert" data-slot="worktree-error" class="px-3 pb-2 text-[12px] leading-4 text-destructive">
          {error()}
        </p>
      </Show>
    </div>
  );
}
