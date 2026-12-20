import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger, Switch, toast } from "@bellucode/ui";
import { ChevronRight, Copy, Ellipsis, LocateFixed, PanelLeftClose, PanelLeftOpen } from "lucide-solid";
import { createSignal, For, Show } from "solid-js";
import { useClient } from "../events/provider";
import { copyText } from "../findings/fix-prompt";
import { FileTree } from "./file-tree";
import { FileViewer } from "./file-viewer";

/** Path segments for a breadcrumb: "a/b/c.txt" gives a, b, c.txt. */
export const crumbs = (path: string): string[] => path.split(/[\\/]/).filter(Boolean);

/** Viewer options kept across sessions and reloads. */
export interface FileViewOptions {
  treeOpen: boolean;
  lineNumbers: boolean;
  wrap: boolean;
}
const OPTIONS_KEY = "bellu.files.view";
export const DEFAULT_FILE_VIEW: FileViewOptions = { treeOpen: true, lineNumbers: true, wrap: false };

export function readFileView(): FileViewOptions {
  try {
    const raw = globalThis.localStorage?.getItem(OPTIONS_KEY);
    const v = raw ? (JSON.parse(raw) as Partial<FileViewOptions>) : {};
    return {
      treeOpen: typeof v.treeOpen === "boolean" ? v.treeOpen : DEFAULT_FILE_VIEW.treeOpen,
      lineNumbers: typeof v.lineNumbers === "boolean" ? v.lineNumbers : DEFAULT_FILE_VIEW.lineNumbers,
      wrap: typeof v.wrap === "boolean" ? v.wrap : DEFAULT_FILE_VIEW.wrap,
    };
  } catch {
    return { ...DEFAULT_FILE_VIEW };
  }
}

function writeFileView(v: FileViewOptions) {
  try {
    globalThis.localStorage?.setItem(OPTIONS_KEY, JSON.stringify(v));
  } catch {
    // Storage can be full or blocked; the choice then lasts for this page only.
  }
}

const ICON_BUTTON =
  "inline-flex size-6 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";
const ITEM = "gap-2 text-[13px]";

/** File browser of the dock: the folder tree on the left (can be collapsed), the open file on the right. */
export function FilesPanel(props: { sessionId: string; file?: { path: string; line?: number } | null; onOpen: (path: string) => void }) {
  const client = useClient();
  const [view, setViewSignal] = createSignal<FileViewOptions>(readFileView());
  const setView = (patch: Partial<FileViewOptions>) => {
    const next = { ...view(), ...patch };
    setViewSignal(next);
    writeFileView(next);
  };
  const [revealTick, setRevealTick] = createSignal(0);
  const copyPath = async (path: string) => {
    try {
      await copyText(path);
      toast.success("Path copied.");
    } catch {
      toast.error("Could not copy the path.");
    }
  };
  return (
    <div data-files-panel class="flex min-h-0 flex-1 flex-col">
      <div class="flex h-8 shrink-0 items-center gap-1 border-b border-hairline px-1.5 text-[12px] text-muted-foreground">
        <button
          type="button"
          data-toggle-tree
          aria-label={view().treeOpen ? "Hide file list" : "Show file list"}
          title={view().treeOpen ? "Hide file list" : "Show file list"}
          aria-pressed={view().treeOpen}
          onClick={() => setView({ treeOpen: !view().treeOpen })}
          class={ICON_BUTTON}
        >
          <Show when={view().treeOpen} fallback={<PanelLeftOpen size={14} />}>
            <PanelLeftClose size={14} />
          </Show>
        </button>
        <Show when={props.file} fallback={<span class="flex-1" />}>
          {(f) => (
            <>
              <nav aria-label="File path" class="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto px-1">
                <For each={crumbs(f().path)}>
                  {(part, i) => (
                    <>
                      <Show when={i() > 0}>
                        <ChevronRight size={12} class="shrink-0 text-icon-muted" />
                      </Show>
                      <span class={i() === crumbs(f().path).length - 1 ? "shrink-0 text-foreground" : "shrink-0"}>{part}</span>
                    </>
                  )}
                </For>
              </nav>
              <DropdownMenu placement="bottom-end">
                <DropdownMenuTrigger aria-label="File options" title="File options" class={ICON_BUTTON}>
                  <Ellipsis size={14} />
                </DropdownMenuTrigger>
                <DropdownMenuContent class="w-60">
                  <DropdownMenuItem
                    class={ITEM}
                    data-file-reveal
                    onSelect={() => {
                      setView({ treeOpen: true });
                      setRevealTick(revealTick() + 1);
                    }}
                  >
                    <LocateFixed size={14} class="text-icon-muted" />
                    <span class="flex-1">Reveal in file list</span>
                  </DropdownMenuItem>
                  <DropdownMenuItem class={ITEM} data-file-copy-path onSelect={() => void copyPath(f().path)}>
                    <Copy size={14} class="text-icon-muted" />
                    <span class="flex-1">Copy relative path</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    class={ITEM}
                    closeOnSelect={false}
                    data-file-line-numbers
                    onSelect={() => setView({ lineNumbers: !view().lineNumbers })}
                  >
                    <span class="flex-1">Line numbers</span>
                    <span aria-hidden="true" class="pointer-events-none">
                      <Switch checked={view().lineNumbers} onChange={() => undefined} />
                    </span>
                  </DropdownMenuItem>
                  <DropdownMenuItem class={ITEM} closeOnSelect={false} data-file-wrap onSelect={() => setView({ wrap: !view().wrap })}>
                    <span class="flex-1">Word wrap</span>
                    <span aria-hidden="true" class="pointer-events-none">
                      <Switch checked={view().wrap} onChange={() => undefined} />
                    </span>
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          )}
        </Show>
      </div>
      <div class="flex min-h-0 flex-1">
        <Show when={view().treeOpen}>
          <FileTree
            class="w-56 shrink-0 border-e border-hairline"
            selected={props.file?.path}
            revealTick={revealTick()}
            list={(path) => client.session.tree(props.sessionId, path ? { path } : {})}
            onOpen={props.onOpen}
          />
        </Show>
        <div class="flex min-h-0 min-w-0 flex-1 flex-col">
          <Show
            when={props.file}
            keyed
            fallback={
              <p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">
                {view().treeOpen ? "Pick a file on the left to view it." : "Show the file list to pick a file."}
              </p>
            }
          >
            {(f) => (
              <FileViewer
                sessionId={props.sessionId}
                path={f.path}
                line={f.line}
                lineNumbers={view().lineNumbers}
                wrap={view().wrap}
                hidePath
              />
            )}
          </Show>
        </div>
      </div>
    </div>
  );
}
