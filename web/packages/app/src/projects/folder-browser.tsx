import type { FsDirs } from "@bellucode/client";
import { Button, Input, ScrollArea } from "@bellucode/ui";
import { ChevronRight, Folder, FolderGit2 } from "lucide-solid";
import { createSignal, For, onMount, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { breadcrumbs } from "./logic/path";
import { desktop } from "../desktop";

export const DIRS_LIMIT = 500;

/**
 * Lists the sub-folders of a folder with a breadcrumb, Parent and Home controls and a path input.
 * `onChange` receives the absolute path of the listed folder, or null while there is no valid listing.
 * All server text is rendered as text nodes.
 */
export function FolderBrowser(props: { start?: string; onChange?: (path: string | null) => void }) {
  const client = useClient();
  const [listing, setListing] = createSignal<FsDirs>();
  const [error, setError] = createSignal<string>();
  const [loading, setLoading] = createSignal(false);
  const [input, setInput] = createSignal(props.start ?? "");
  let seq = 0;

  const go = async (path?: string) => {
    const mine = ++seq;
    setLoading(true);
    setError(undefined);
    try {
      const result = await client.fs.dirs(path ? { path } : undefined);
      if (mine !== seq) return;
      setListing(result);
      setInput(result.path);
      props.onChange?.(result.path);
    } catch (e) {
      if (mine !== seq) return;
      setError(describeError(e));
      props.onChange?.(null);
    } finally {
      if (mine === seq) setLoading(false);
    }
  };

  onMount(() => void go(props.start));
  // In the desktop app the native folder dialog is offered as well; the chosen folder is listed as usual.
  const native = desktop();
  const browse = async () => {
    const path = await native?.openDirectory().catch(() => null);
    if (path) void go(path);
  };

  const submit = (e: SubmitEvent) => {
    e.preventDefault();
    const path = input().trim();
    if (path) void go(path);
  };

  return (
    <div data-component="folder-browser" class="flex flex-col gap-2">
      <form class="flex items-center gap-2" onSubmit={submit}>
        <Button type="button" variant="outline" size="sm" data-slot="home" onClick={() => void go()}>
          Home
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-slot="parent"
          disabled={!listing()?.parent}
          onClick={() => void go(listing()?.parent)}
        >
          Parent
        </Button>
        <Input
          aria-label="Folder path"
          data-slot="path-input"
          class="h-7 min-w-0 flex-1 text-[12px]"
          placeholder="/path or ~/path"
          value={input()}
          onInput={(e) => setInput(e.currentTarget.value)}
        />
        <Button type="submit" variant="secondary" size="sm" data-slot="go">
          Go
        </Button>
        <Show when={native}>
          <Button type="button" variant="outline" size="sm" data-slot="browse" onClick={() => void browse()}>
            Browse…
          </Button>
        </Show>
      </form>
      <Show when={listing()}>
        {(l) => (
          <nav aria-label="Breadcrumb" data-slot="breadcrumb" class="flex flex-wrap items-center gap-0.5 text-[12px] text-muted-foreground">
            <For each={breadcrumbs(l().path)}>
              {(crumb, i) => (
                <>
                  <Show when={i() > 0}>
                    <ChevronRight size={11} class="shrink-0 text-fg-faint" aria-hidden="true" />
                  </Show>
                  <button
                    type="button"
                    data-slot="crumb"
                    class="rounded-md px-1 transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    onClick={() => void go(crumb.path)}
                  >
                    {crumb.name}
                  </button>
                </>
              )}
            </For>
          </nav>
        )}
      </Show>
      <Show when={error()}>
        <p role="alert" data-slot="folder-error" class="text-[12px] text-danger">
          {error()}
        </p>
      </Show>
      <Show when={listing()?.truncated}>
        <p data-slot="truncated" class="text-[12px] text-muted-foreground">
          {`Only the first ${DIRS_LIMIT} folders are listed. Type a path to open another folder.`}
        </p>
      </Show>
      <ScrollArea class="max-h-72 rounded-lg border border-hairline bg-layer-1" aria-busy={loading()}>
        <ul data-slot="folder-list" class="flex flex-col">
          <For each={listing()?.dirs ?? []}>
            {(dir) => (
              <li>
                <button
                  type="button"
                  data-slot="folder-row"
                  class="flex h-8 w-full items-center gap-2 px-3 text-left text-[13px] text-foreground transition-colors duration-120 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none"
                  onClick={() => void go(dir.path)}
                >
                  <Show when={dir.git} fallback={<Folder size={14} class="shrink-0 text-icon-muted" aria-hidden="true" />}>
                    <FolderGit2 size={14} class="shrink-0 text-icon-muted" aria-hidden="true" />
                  </Show>
                  <span class="min-w-0 flex-1 truncate">{dir.name}</span>
                  <Show when={dir.git}>
                    <span data-slot="git-tag" class="shrink-0 rounded-md border border-hairline px-1.5 text-[11px] leading-4 text-muted-foreground">
                      git
                    </span>
                  </Show>
                </button>
              </li>
            )}
          </For>
        </ul>
        <Show when={listing() && (listing()?.dirs ?? []).length === 0}>
          <p data-slot="empty" class="px-3 py-3 text-[12px] text-muted-foreground">
            No sub-folders
          </p>
        </Show>
      </ScrollArea>
    </div>
  );
}
