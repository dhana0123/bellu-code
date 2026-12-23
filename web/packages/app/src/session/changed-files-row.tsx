import type { FileChange, SessionDiff } from "@bellucode/client";
import { Button, cn } from "@bellucode/ui";
import { ChevronRight } from "lucide-solid";
import { createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { DiffView } from "./diff-view";
import { diffTotals, patchToViewLines, statusMark } from "./logic/diff";

/** One listed file of a changed-files row. */
export type ChangedFileRow = { path: string; status: string; additions: number; deletions: number };

/** The rows a changed-files row lists: one per file, in the order the diff returns them (Req 12.3). */
export function fileRows(files: readonly Pick<FileChange, "path" | "status" | "additions" | "deletions">[]): ChangedFileRow[] {
  return files.map((f) => ({ path: f.path, status: f.status, additions: f.additions, deletions: f.deletions }));
}

const STATUS_TONE: Record<string, string> = { added: "text-success", deleted: "text-danger", modified: "text-warning" };

type Load = { state: "loading" } | { state: "ready"; diff: SessionDiff } | { state: "error"; message: string };

function optional<T>(use: () => T): T | undefined {
  try {
    return use();
  } catch {
    return undefined;
  }
}

/**
 * The files one assistant turn changed, shown after the turn when `showTurnDiffs` is on (Req 12.2). Loads the
 * turn-scoped session diff on mount and again on `session.diff` for a message of the turn. Renders nothing while
 * loading, for zero files, or when change tracking is disabled (Req 12.4). A failed load shows the error and
 * Retry inside the row only (Req 12.7).
 */
export function ChangedFilesRow(props: {
  sessionId: string;
  /** Any message of the turn; the server scopes the diff to that message's turn. */
  userMessageId: string;
  /** Messages of the turn; a `session.diff` event for one of them reloads the row. */
  turnMessageIds?: readonly string[];
}) {
  const client = optional(useClient);
  const events = optional(useEvents);
  const [load, setLoad] = createSignal<Load>({ state: "loading" });
  const [selected, setSelected] = createSignal<string | null>(null);
  let seq = 0;
  const fetchDiff = async () => {
    if (!client) return;
    const mine = ++seq;
    try {
      const diff = await client.session.diff(props.sessionId, { message_id: props.userMessageId, patch: true });
      if (mine === seq) setLoad({ state: "ready", diff });
    } catch (e) {
      if (mine === seq) setLoad({ state: "error", message: describeError(e) });
    }
  };
  onMount(() => {
    void fetchDiff();
    if (!events) return;
    const off = events.listen((event) => {
      if (event.type !== "session.diff" || event.data.session_id !== props.sessionId) return;
      const id = event.data.message_id;
      if (id === props.userMessageId || props.turnMessageIds?.includes(id)) void fetchDiff();
    });
    onCleanup(off);
  });
  const files = (): FileChange[] => {
    const l = load();
    return l.state === "ready" && l.diff.mode !== "disabled" ? (l.diff.files ?? []) : [];
  };
  const byPath = (path: string) => files().find((f) => f.path === path);
  const totals = () => diffTotals(files());
  const toggle = (path: string) => setSelected((cur) => (cur === path ? null : path));
  return (
    <>
      <Show when={load().state === "error" && (load() as Extract<Load, { state: "error" }>)}>
        {(err) => (
          <section data-changed-files data-state="error" aria-label="Changed files" class="flex w-full items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-[13px]">
            <p role="alert" data-changed-files-error class="min-w-0 flex-1 text-danger">
              Could not load changed files: {err().message}
            </p>
            <Button variant="ghost" size="sm" data-changed-files-retry onClick={() => void fetchDiff()}>
              Retry
            </Button>
          </section>
        )}
      </Show>
      <Show when={files().length > 0}>
        <section data-changed-files data-state="ready" aria-label="Changed files" class="w-full overflow-hidden rounded-lg border border-hairline bg-layer-1">
          <div class="flex h-8 items-center gap-2 border-b border-hairline px-3 text-[12px] leading-4 text-muted-foreground tabular-nums">
            <span>
              {totals().files} {totals().files === 1 ? "file" : "files"} changed
            </span>
            <span class="text-success">+{totals().additions}</span>
            <span class="text-danger">−{totals().deletions}</span>
          </div>
          <ul>
            <For each={fileRows(files())}>
              {(row) => (
                <li data-changed-file={row.path} class="border-b border-hairline last:border-b-0">
                  <button
                    type="button"
                    aria-expanded={selected() === row.path}
                    onClick={() => toggle(row.path)}
                    class="flex h-8 w-full min-w-0 items-center gap-2 px-3 text-start text-[13px] leading-4 transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none"
                  >
                    <ChevronRight size={13} class={cn("shrink-0 text-icon-muted transition-transform duration-150", selected() === row.path && "rotate-90")} />
                    <span data-changed-file-status={row.status} title={row.status} class={cn("w-3 shrink-0 font-mono text-[11px]", STATUS_TONE[row.status] ?? "text-fg-faint")}>
                      {statusMark(row.status)}
                    </span>
                    <span data-changed-file-path class="min-w-0 flex-1 truncate font-mono text-[12px] text-foreground" title={row.path}>
                      {row.path}
                    </span>
                    <span data-changed-file-added class="shrink-0 font-mono text-[11px] text-success">+{row.additions}</span>
                    <span data-changed-file-removed class="shrink-0 font-mono text-[11px] text-danger">−{row.deletions}</span>
                  </button>
                  <Show when={selected() === row.path && byPath(row.path)}>
                    {(file) => (
                      <Show
                        when={file().patch}
                        fallback={
                          <p data-changed-file-empty class="px-9 pb-2 text-[12px] text-fg-faint">
                            {file().binary ? "Binary file" : "No text changes"}
                          </p>
                        }
                      >
                        {(patch) => <DiffView lines={patchToViewLines(patch())} path={row.path} />}
                      </Show>
                    )}
                  </Show>
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
    </>
  );
}
