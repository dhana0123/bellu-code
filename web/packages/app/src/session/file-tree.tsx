import type { TreeEntry } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ChevronRight, File, Folder, FolderOpen } from "lucide-solid";
import { createEffect, createSignal, For, Match, on, onMount, Show, Switch } from "solid-js";
import { describeError } from "../shell/errors";

type Listing = { state: "loading" } | { state: "ok"; entries: TreeEntry[]; truncated: boolean } | { state: "error"; message: string };
/** Reads one folder; "" is the session folder. */
export type ListFolder = (path: string) => Promise<{ entries: TreeEntry[] | null; truncated: boolean }>;

/** Folders that hold the given file path, outermost first: "a/b/c.txt" gives "a", "a/b". */
export function ancestors(path: string): string[] {
  const parts = path.split("/").filter(Boolean);
  return parts.slice(0, -1).map((_, i) => parts.slice(0, i + 1).join("/"));
}

/** Folder tree of a session; folders load when first opened. `selected` is a file path relative to the session folder. */
export function FileTree(props: {
  list: ListFolder;
  selected?: string;
  onOpen: (path: string) => void;
  class?: string;
  /** Changing this number opens the selected file's folders and scrolls the file into view. */
  revealTick?: number;
}) {
  const [listings, setListings] = createSignal<Record<string, Listing>>({});
  const [open, setOpen] = createSignal<ReadonlySet<string>>(new Set());
  const load = async (path: string) => {
    setListings((l) => ({ ...l, [path]: { state: "loading" } }));
    try {
      const res = await props.list(path);
      setListings((l) => ({ ...l, [path]: { state: "ok", entries: res.entries ?? [], truncated: res.truncated } }));
    } catch (e) {
      setListings((l) => ({ ...l, [path]: { state: "error", message: describeError(e) } }));
    }
  };
  const toggle = (path: string) => {
    const next = new Set(open());
    if (next.has(path)) next.delete(path);
    else {
      next.add(path);
      if (!listings()[path] || listings()[path]!.state === "error") void load(path);
    }
    setOpen(next);
  };
  let nav: HTMLElement | undefined;
  createEffect(
    on(
      () => props.revealTick,
      () => {
        const sel = props.selected;
        if (!sel) return;
        const up = ancestors(sel);
        setOpen((cur) => new Set([...cur, ...up]));
        for (const p of up) if (!listings()[p] || listings()[p]!.state === "error") void load(p);
        // The rows mount as their folders load; try for a short while.
        let tries = 0;
        const find = () => {
          const el = [...(nav?.querySelectorAll<HTMLElement>("[data-tree-path]") ?? [])].find((n) => n.dataset.treePath === sel);
          if (el) el.scrollIntoView?.({ block: "nearest" });
          else if (tries++ < 20) setTimeout(find, 50);
        };
        find();
      },
      { defer: true },
    ),
  );
  onMount(() => {
    void load("");
    // Reveal the selected file.
    const up = props.selected ? ancestors(props.selected) : [];
    if (up.length) {
      setOpen(new Set(up));
      for (const p of up) void load(p);
    }
  });

  const Level = (p: { path: string; depth: number }) => (
    <Switch>
      <Match when={listings()[p.path]?.state === "loading"}>
        <p class="py-1 text-[12px] text-muted-foreground">
          <span class={indent(p.depth)}>Loading…</span>
        </p>
      </Match>
      <Match when={listings()[p.path]?.state === "error"}>
        <p role="alert" class={cn("py-1 text-[12px] text-danger", indent(p.depth))}>
          {(listings()[p.path] as { message: string }).message}
        </p>
      </Match>
      <Match when={listings()[p.path]?.state === "ok"}>
        <ul role={p.depth === 0 ? "tree" : "group"} aria-label={p.depth === 0 ? "Files" : undefined}>
          <For each={(listings()[p.path] as { entries: TreeEntry[] }).entries}>
            {(entry) => (
              <li role="treeitem" aria-expanded={entry.dir ? open().has(entry.path) : undefined} aria-selected={props.selected === entry.path}>
                <button
                  type="button"
                  data-tree-path={entry.path}
                  title={entry.path}
                  onClick={() => (entry.dir ? toggle(entry.path) : props.onOpen(entry.path))}
                  class={cn(
                    "flex h-7 w-full min-w-0 items-center gap-1.5 rounded-md pe-2 text-start text-[13px] leading-4 transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    indent(p.depth),
                    props.selected === entry.path ? "bg-layer-3 text-foreground" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  <Show when={entry.dir} fallback={<span class="w-3 shrink-0" />}>
                    <ChevronRight size={12} class={cn("shrink-0 text-icon-muted transition-transform duration-120", open().has(entry.path) && "rotate-90")} />
                  </Show>
                  <Show when={entry.dir} fallback={<File size={14} class="shrink-0 text-icon-muted" />}>
                    <Show when={open().has(entry.path)} fallback={<Folder size={14} class="shrink-0 text-icon-muted" />}>
                      <FolderOpen size={14} class="shrink-0 text-icon-muted" />
                    </Show>
                  </Show>
                  <span class="min-w-0 truncate">{entry.name}</span>
                </button>
                <Show when={entry.dir && open().has(entry.path)}>
                  <Level path={entry.path} depth={p.depth + 1} />
                </Show>
              </li>
            )}
          </For>
          <Show when={(listings()[p.path] as { truncated: boolean }).truncated}>
            <li class={cn("py-1 text-[12px] text-muted-foreground", indent(p.depth))}>More files not shown</li>
          </Show>
        </ul>
      </Match>
    </Switch>
  );
  return (
    <nav ref={nav} data-file-tree aria-label="Files" class={cn("min-h-0 overflow-y-auto p-1.5", props.class)}>
      <Level path="" depth={0} />
    </nav>
  );
}

const INDENT = ["ps-1", "ps-4", "ps-7", "ps-10", "ps-13", "ps-16", "ps-19", "ps-22"];
/** Left padding per depth as fixed utility classes (no inline styles). */
function indent(depth: number): string {
  return INDENT[Math.min(depth, INDENT.length - 1)]!;
}
