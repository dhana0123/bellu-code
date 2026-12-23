import type { SessionInfo, Worktree } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { GitBranch, Plus } from "lucide-solid";
import { createEffect, createSignal, on, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { branchFromTitle, branchProblem, folderName, worktreeOf } from "./logic/worktree";

const ACTION =
  "inline-flex h-6 shrink-0 items-center rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

type WorktreeProps = { session: SessionInfo | undefined; busy: boolean };

/**
 * State and actions of the session's git worktree, shared by the button under the composer and the bar above
 * it, so both show the same thing.
 */
export function createWorktree(props: WorktreeProps) {
  const client = useClient();
  const [list, setList] = createSignal<readonly Worktree[]>([]);
  const [available, setAvailable] = createSignal(true);
  const [creating, setCreating] = createSignal(false);
  const [branch, setBranch] = createSignal("");
  const [working, setWorking] = createSignal(false);
  const [confirmDiscard, setConfirmDiscard] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);

  const load = async () => {
    try {
      // The session's own project: a session of another project than the server's would otherwise list (and
      // finish) the wrong project's worktrees.
      const project = props.session?.project_id;
      const res = await client.worktree.list(project ? { project } : undefined);
      setList(res.data ?? []);
      setAvailable(true);
    } catch {
      // Not a git project, or worktrees are off: hide the control.
      setAvailable(false);
    }
  };
  createEffect(on([() => props.session?.directory, () => props.session?.project_id], () => void load()));
  const current = () => worktreeOf(list(), props.session?.directory);
  // Only a folder that is one of the project's worktrees gets the worktree strip. A session may work in another
  // folder (such as the project folder itself), which has nothing to merge or discard.
  const inWorktree = () => !!current();

  const act = async (action: () => Promise<unknown>) => {
    if (working()) return;
    setWorking(true);
    setError(null);
    try {
      await action();
      setConfirmDiscard(false);
      await load();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(false);
    }
  };

  const create = () => {
    const name = branch().trim();
    const problem = branchProblem(name);
    if (problem) return setError(problem);
    const id = props.session?.id;
    if (!id) return;
    void act(async () => {
      const project = props.session?.project_id;
      await client.worktree.create(project ? { branch: name, session_id: id, project_id: project } : { branch: name, session_id: id });
      setCreating(false);
    });
  };
  const back = () => props.session && void act(() => client.session.directory(props.session!.id, { directory: "" }));
  const finish = (merge: boolean) => {
    const dir = props.session?.directory;
    const project = props.session?.project_id;
    if (dir)
      void act(() =>
        client.worktree.finish({ directory: dir, ...(merge ? { merge: true } : {}), ...(project ? { project_id: project } : {}) }),
      );
  };

  return {
    props, available, creating, setCreating, branch, setBranch, working, confirmDiscard, setConfirmDiscard,
    error, setError, current, inWorktree, create, back, finish,
    start: () => {
      setBranch(branchFromTitle(props.session?.title));
      setError(null);
      setCreating(true);
    },
  };
}

export type WorktreeState = ReturnType<typeof createWorktree>;

/** "New worktree" button for the row under the composer; hidden while the form is open or in a worktree. */
export function WorktreeButton(props: { wt: WorktreeState; class?: string }) {
  const w = props.wt;
  return (
    <Show when={w.available() && w.props.session && !w.inWorktree() && !w.creating()}>
      <button type="button" data-worktree-new disabled={w.props.busy} onClick={w.start} class={cn(ACTION, "gap-1", props.class)}>
        <Plus size={12} /> New worktree
      </button>
    </Show>
  );
}

/**
 * Bar above the composer: the branch form once "New worktree" is clicked, the strip with back, merge and
 * discard while the session works in a worktree, and any error. Renders nothing otherwise.
 */
export function WorktreeBar(props: { wt: WorktreeState; class?: string }) {
  const w = props.wt;
  return (
    <Show when={w.available() && w.props.session && (w.inWorktree() || w.creating() || w.error())}>
      <div data-component="worktree-panel" class={cn("flex flex-col gap-1", props.class)}>
        <Show
          when={w.inWorktree()}
          fallback={
            <Show when={w.creating()}>
              <form
                data-worktree-form
                class="flex items-center gap-1.5 rounded-lg border border-hairline bg-layer-1 px-2 py-1.5"
                onSubmit={(e) => {
                  e.preventDefault();
                  w.create();
                }}
              >
                <GitBranch size={13} class="shrink-0 text-icon-muted" />
                <input
                  aria-label="Branch name"
                  autofocus
                  value={w.branch()}
                  onInput={(e) => w.setBranch(e.currentTarget.value)}
                  disabled={w.working()}
                  class="min-w-0 flex-1 bg-transparent font-mono text-[12px] leading-4 text-foreground outline-none placeholder:text-fg-faint"
                  placeholder="branch-name"
                />
                <button type="submit" disabled={w.working() || w.props.busy} class={cn(ACTION, "text-foreground")}>
                  Create
                </button>
                <button
                  type="button"
                  disabled={w.working()}
                  onClick={() => {
                    w.setCreating(false);
                    w.setError(null);
                  }}
                  class={ACTION}
                >
                  Cancel
                </button>
              </form>
            </Show>
          }
        >
          <div
            role="status"
            data-worktree-strip
            class="flex min-w-0 items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-2.5 py-1.5 text-[12px] leading-4"
          >
            <GitBranch size={13} class="shrink-0 text-icon-muted" />
            <span class="min-w-0 truncate text-foreground" title={w.props.session?.directory}>
              <span data-worktree-branch class="font-mono">{w.current()?.branch ?? "worktree"}</span>
              <span class="ms-1.5 text-fg-faint">{folderName(w.props.session?.directory ?? "")}</span>
            </span>
            <span class="flex-1" />
            <Show
              when={w.confirmDiscard()}
              fallback={
                <>
                  <button type="button" disabled={w.working() || w.props.busy} onClick={w.back} class={ACTION}>
                    Back to project
                  </button>
                  <button type="button" disabled={w.working() || w.props.busy} onClick={() => w.finish(true)} class={ACTION}>
                    Merge
                  </button>
                  <button type="button" disabled={w.working() || w.props.busy} onClick={() => w.setConfirmDiscard(true)} class={ACTION}>
                    Discard
                  </button>
                </>
              }
            >
              <span class="shrink-0 text-muted-foreground">Delete the branch and its changes?</span>
              <button type="button" disabled={w.working()} onClick={() => w.finish(false)} class={cn(ACTION, "text-danger")}>
                Discard
              </button>
              <button type="button" disabled={w.working()} onClick={() => w.setConfirmDiscard(false)} class={ACTION}>
                Keep
              </button>
            </Show>
          </div>
        </Show>
        <Show when={w.error()}>{(m) => <p role="alert" data-worktree-error class="px-1 text-[12px] leading-4 text-danger">{m()}</p>}</Show>
      </div>
    </Show>
  );
}

/** The bar with the button under it, in one place (kept for callers and tests that use one component). */
export function WorktreePanel(props: WorktreeProps & { class?: string }) {
  const wt = createWorktree(props);
  return (
    <div class={cn("flex flex-col gap-1", props.class)}>
      <WorktreeBar wt={wt} />
      <WorktreeButton wt={wt} class="self-start" />
    </div>
  );
}
