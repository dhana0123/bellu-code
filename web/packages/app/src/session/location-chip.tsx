import type { SessionInfo, Worktree } from "@bellucode/client";
import { Alert, AlertDescription, DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from "@bellucode/ui";
import { Check, ChevronDown, FolderOpen, Laptop, TriangleAlert } from "lucide-solid";
import { createEffect, createSignal, For, on, Show } from "solid-js";
import type { BelluClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { isMissing, locationLabel, locationTooltip } from "./logic/location";

const CHIP =
  "inline-flex h-6 min-w-0 max-w-64 items-center gap-1 rounded-md px-1.5 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";
const ITEM = "flex items-center gap-2 text-[12px] leading-4";

/**
 * State of a session's folder: its info, the project's worktrees, and the last switch error.
 * Calls that are missing or fail leave the previous folder in place.
 */
export function createLocation(client: BelluClient, sessionId: () => string, busy: () => boolean = () => false) {
  const [info, setInfo] = createSignal<SessionInfo | undefined>(undefined);
  const [worktrees, setWorktrees] = createSignal<readonly Worktree[]>([]);
  const [error, setError] = createSignal<string | null>(null);
  const [working, setWorking] = createSignal(false);

  const refresh = async () => {
    const id = sessionId();
    try {
      const next = await client.session.get(id);
      if (id === sessionId()) setInfo(next);
    } catch {
      // Keep what is known; the chip falls back to the project folder.
    }
  };
  const loadWorktrees = async () => {
    try {
      const res = await client.worktree.list();
      setWorktrees(res.data ?? []);
    } catch {
      setWorktrees([]);
    }
  };
  createEffect(
    on(sessionId, () => {
      setInfo(undefined);
      setError(null);
      void refresh();
    }),
  );
  createEffect(on(busy, () => void refresh(), { defer: true }));

  /** Switches the session folder; "" returns to the project folder. */
  const choose = async (directory: string) => {
    if (working()) return;
    const id = sessionId();
    setWorking(true);
    setError(null);
    try {
      const next = await client.session.directory(id, { directory });
      if (id === sessionId()) setInfo(next);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(false);
    }
  };
  return { info, worktrees, error, working, choose, loadWorktrees, dismissError: () => setError(null) };
}

export type LocationState = ReturnType<typeof createLocation>;

/** Shows the session folder (last two segments, full path in the tooltip) and switches it among the project's worktrees. */
export function LocationChip(props: { state: LocationState }) {
  const s = props.state;
  const dir = () => s.info()?.directory ?? "";
  return (
    <DropdownMenu onOpenChange={(open: boolean) => open && void s.loadWorktrees()}>
      <DropdownMenuTrigger data-location-chip title={dir() ? locationTooltip(dir()) : "Project folder"} disabled={s.working()} class={CHIP}>
        <Laptop size={12} />
        <span data-location-label class="min-w-0 truncate">
          {dir() ? locationLabel(dir()) : "Project folder"}
        </span>
        <ChevronDown size={12} />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="max-h-80 w-72 overflow-y-auto">
        <DropdownMenuGroup>
          <DropdownMenuLabel class="text-[11px] text-muted-foreground">Folder</DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuItem data-location-option="" class={ITEM} onSelect={() => void s.choose("")}>
          <FolderOpen size={12} />
          <span class="min-w-0 flex-1 truncate">Project folder</span>
          <Show when={!dir()}>
            <Check size={12} />
          </Show>
        </DropdownMenuItem>
        <For each={s.worktrees()}>
          {(w) => (
            <DropdownMenuItem data-location-option={w.directory} title={w.directory} class={ITEM} onSelect={() => void s.choose(w.directory)}>
              <FolderOpen size={12} />
              <span class="min-w-0 flex-1 truncate">{w.branch || locationLabel(w.directory)}</span>
              <Show when={w.directory === dir()}>
                <Check size={12} />
              </Show>
            </DropdownMenuItem>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Notices above the Composer: the missing-folder warning with a reset button, and the switch failure alert. */
export function LocationNotice(props: { state: LocationState }) {
  const s = props.state;
  return (
    <>
      <Show when={s.info() && isMissing(s.info()!)}>
        <div
          role="status"
          data-location-missing
          class="flex min-w-0 items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-2.5 py-1.5 text-[12px] leading-4"
        >
          <TriangleAlert size={13} class="shrink-0 text-icon-muted" />
          <span class="min-w-0 flex-1 truncate text-foreground" title={s.info()?.directory}>
            {`The folder ${s.info()?.directory ?? ""} no longer exists.`}
          </span>
          <button
            type="button"
            data-location-reset
            disabled={s.working()}
            onClick={() => void s.choose("")}
            class="inline-flex h-6 shrink-0 items-center rounded-md px-2 text-[12px] leading-4 text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
          >
            Reset to project folder
          </button>
        </div>
      </Show>
      <Show when={s.error()}>
        {(m) => (
          <Alert variant="destructive" data-location-error>
            <AlertDescription>{m()}</AlertDescription>
          </Alert>
        )}
      </Show>
    </>
  );
}
