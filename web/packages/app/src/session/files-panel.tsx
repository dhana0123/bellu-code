import { ChevronRight } from "lucide-solid";
import { For, Show } from "solid-js";
import { useClient } from "../events/provider";
import { FileTree } from "./file-tree";
import { FileViewer } from "./file-viewer";

/** Path segments for a breadcrumb: "a/b/c.txt" gives a, b, c.txt. */
export const crumbs = (path: string): string[] => path.split(/[\\/]/).filter(Boolean);

/** File browser of the dock: the folder tree on the left, the open file on the right. */
export function FilesPanel(props: { sessionId: string; file?: { path: string; line?: number } | null; onOpen: (path: string) => void }) {
  const client = useClient();
  return (
    <div data-files-panel class="flex min-h-0 flex-1">
      <FileTree
        class="w-56 shrink-0 border-e border-hairline"
        selected={props.file?.path}
        list={(path) => client.session.tree(props.sessionId, path ? { path } : {})}
        onOpen={props.onOpen}
      />
      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <Show
          when={props.file}
          keyed
          fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Pick a file on the left to view it.</p>}
        >
          {(f) => (
            <>
              <nav aria-label="File path" class="flex h-8 shrink-0 items-center gap-0.5 overflow-x-auto border-b border-hairline px-3 text-[12px] text-muted-foreground">
                <For each={crumbs(f.path)}>
                  {(part, i) => (
                    <>
                      <Show when={i() > 0}>
                        <ChevronRight size={12} class="shrink-0 text-icon-muted" />
                      </Show>
                      <span class={i() === crumbs(f.path).length - 1 ? "shrink-0 text-foreground" : "shrink-0"}>{part}</span>
                    </>
                  )}
                </For>
              </nav>
              <FileViewer sessionId={props.sessionId} path={f.path} line={f.line} />
            </>
          )}
        </Show>
      </div>
    </div>
  );
}
