import type { FsDirs } from "@bellucode/client";
import { Button, Input, ScrollArea } from "@bellucode/ui";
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
          placeholder="/path or ~/path"
          value={input()}
          onInput={(e) => setInput(e.currentTarget.value)}
        />
        <Button type="submit" size="sm" data-slot="go">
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
          <nav aria-label="Breadcrumb" data-slot="breadcrumb" class="flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
            <For each={breadcrumbs(l().path)}>
              {(crumb) => (
                <button
                  type="button"
                  data-slot="crumb"
                  class="rounded-md px-1 hover:bg-muted hover:text-foreground"
                  onClick={() => void go(crumb.path)}
                >
                  {crumb.name}
                </button>
              )}
            </For>
          </nav>
        )}
      </Show>
      <Show when={error()}>
        <p role="alert" data-slot="folder-error" class="text-sm text-danger">
          {error()}
        </p>
      </Show>
      <Show when={listing()?.truncated}>
        <p data-slot="truncated" class="text-sm text-muted-foreground">
          {`Only the first ${DIRS_LIMIT} folders are listed. Type a path to open another folder.`}
        </p>
      </Show>
      <ScrollArea class="max-h-72 rounded-md border border-border" aria-busy={loading()}>
        <ul data-slot="folder-list" class="flex flex-col">
          <For each={listing()?.dirs ?? []}>
            {(dir) => (
              <li>
                <button
                  type="button"
                  data-slot="folder-row"
                  class="flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left text-sm hover:bg-muted"
                  onClick={() => void go(dir.path)}
                >
                  <span class="truncate">{dir.name}</span>
                  <Show when={dir.git}>
                    <span data-slot="git-tag" class="rounded-md border border-border px-1 text-xs text-muted-foreground">
                      git
                    </span>
                  </Show>
                </button>
              </li>
            )}
          </For>
        </ul>
        <Show when={listing() && (listing()?.dirs ?? []).length === 0}>
          <p data-slot="empty" class="px-3 py-2 text-sm text-muted-foreground">
            No sub-folders
          </p>
        </Show>
      </ScrollArea>
    </div>
  );
}
