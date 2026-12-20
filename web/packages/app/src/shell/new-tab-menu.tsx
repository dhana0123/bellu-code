import { MenuPanelItem, MenuPanelSearch, MenuPanelSection, Popover, PopoverContent, PopoverTrigger } from "@bellucode/ui";
import { FileText, Plus } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, onCleanup, Show, type JSX } from "solid-js";
import { Dynamic } from "solid-js/web";
import { useClient } from "../events/provider";

export interface TabTool {
  id: string;
  label: string;
  icon: (p: { size?: number; class?: string }) => JSX.Element;
}

type Item = { kind: "tool"; tool: TabTool } | { kind: "file"; path: string };

const FILE_LIMIT = 8;
const SEARCH_DELAY_MS = 150;

/** Tools whose label contains the query, ignoring case; every tool for an empty query. */
export function matchTools(tools: readonly TabTool[], query: string): TabTool[] {
  const q = query.trim().toLowerCase();
  return q ? tools.filter((t) => t.label.toLowerCase().includes(q)) : [...tools];
}

function useOptionalClient() {
  try {
    return useClient();
  } catch {
    return undefined;
  }
}

const baseName = (p: string) => p.split("/").filter(Boolean).at(-1) ?? p;
const dirName = (p: string) => p.split("/").slice(0, -1).join("/");

/**
 * The dock's "+" button. Its menu searches the tools and, inside a session, the session's files: typing filters the
 * tools and finds files by name; arrows move, Enter opens. A tool opens as a tab; a file opens in the File tab.
 */
export function NewTabMenu(props: {
  sessionId: string | null;
  tools: readonly TabTool[];
  onOpenTool: (id: string) => void;
  onOpenFile: (path: string) => void;
}) {
  const client = useOptionalClient();
  const [open, setOpen] = createSignal(false);
  const [query, setQuery] = createSignal("");
  const [files, setFiles] = createSignal<readonly string[]>([]);
  const [index, setIndex] = createSignal(0);

  // Files of the session matching the query, fetched a moment after typing stops; older answers are ignored.
  let seq = 0;
  createEffect(
    on([query, () => props.sessionId, open], ([q, sid, isOpen]) => {
      const text = q.trim();
      const mine = ++seq;
      if (!isOpen || !text || !sid || !client) {
        setFiles([]);
        return;
      }
      const timer = setTimeout(() => {
        client.fs
          .find(sid, { query: text, limit: FILE_LIMIT })
          .then((r) => mine === seq && setFiles(r.paths ?? []))
          .catch(() => mine === seq && setFiles([]));
      }, SEARCH_DELAY_MS);
      onCleanup(() => clearTimeout(timer));
    }),
  );

  const tools = createMemo(() => matchTools(props.tools, query()));
  const items = createMemo<Item[]>(() => [
    ...tools().map((tool): Item => ({ kind: "tool", tool })),
    ...files().map((path): Item => ({ kind: "file", path })),
  ]);
  createEffect(on(items, () => setIndex(0)));

  const close = () => {
    setOpen(false);
    setQuery("");
  };
  const pick = (item: Item | undefined) => {
    if (!item) return;
    if (item.kind === "tool") props.onOpenTool(item.tool.id);
    else props.onOpenFile(item.path);
    close();
  };
  const onKey = (e: KeyboardEvent) => {
    const n = items().length;
    if (e.key === "ArrowDown" && n > 0) {
      e.preventDefault();
      setIndex((i) => (i + 1) % n);
    } else if (e.key === "ArrowUp" && n > 0) {
      e.preventDefault();
      setIndex((i) => (i - 1 + n) % n);
    } else if (e.key === "Enter") {
      e.preventDefault();
      pick(items()[index()]);
    }
  };
  const at = (item: Item) => items().indexOf(item);

  return (
    <Popover open={open()} onOpenChange={(v) => (v ? setOpen(true) : close())} placement="bottom-start" gutter={6}>
      <PopoverTrigger
        aria-label="New tab"
        title="New tab"
        class="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <Plus size={15} />
      </PopoverTrigger>
      <PopoverContent data-component="new-tab-menu" class="w-80 overflow-hidden rounded-lg border border-hairline bg-layer-2 p-0 shadow-float">
        <MenuPanelSearch
          autofocus
          aria-label="Open a file or tool"
          placeholder={props.sessionId ? "Open a file or tool…" : "Open a tool…"}
          value={query()}
          onInput={(e) => setQuery(e.currentTarget.value)}
          onKeyDown={onKey}
        />
        <div role="menu" aria-label="New tab" class="max-h-80 overflow-y-auto py-1">
          <Show when={items().length > 0} fallback={<p class="px-3 py-2 text-[12px] text-muted-foreground">No matches</p>}>
            <MenuPanelSection>
              <For each={items().filter((i): i is Extract<Item, { kind: "tool" }> => i.kind === "tool")}>
                {(item) => (
                  <MenuPanelItem
                    icon={<Dynamic component={item.tool.icon} size={14} />}
                    label={item.tool.label}
                    class={at(item) === index() ? "bg-hover" : undefined}
                    onSelect={() => pick(item)}
                  />
                )}
              </For>
            </MenuPanelSection>
            <Show when={files().length > 0}>
              <MenuPanelSection label="Files">
                <For each={items().filter((i): i is Extract<Item, { kind: "file" }> => i.kind === "file")}>
                  {(item) => (
                    <MenuPanelItem
                      icon={<FileText size={14} />}
                      label={baseName(item.path)}
                      detail={dirName(item.path)}
                      class={at(item) === index() ? "bg-hover" : undefined}
                      onSelect={() => pick(item)}
                    />
                  )}
                </For>
              </MenuPanelSection>
            </Show>
          </Show>
        </div>
      </PopoverContent>
    </Popover>
  );
}
