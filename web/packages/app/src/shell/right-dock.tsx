import { cn } from "@bellucode/ui";
import { useLocation } from "@solidjs/router";
import { Brush, ChevronLeft, Clock, Diff, Gauge, FileText, GitPullRequest, Globe, LayoutTemplate, Maximize2, MessageCircle, Minimize2, PanelRight, Plus, SquareTerminal } from "lucide-solid";
import { createContext, createSignal, For, Match, Show, Switch, useContext, type Accessor, type ParentProps } from "solid-js";
import { ArtifactsPanel } from "../session/artifacts-panel";
import { ChangesPanel } from "../session/changes-panel";
import { ContextTab } from "../session/context-tab";
import { FilesPanel } from "../session/files-panel";
import { PreviewPanel, type Preview } from "./preview-panel";
import { SchedulesPanel } from "../session/schedules-panel";
import { useShellData } from "./shell-data";

interface DockState {
  open: Accessor<boolean>;
  expanded: Accessor<boolean>;
  /** Tool shown in the dock; null shows the launcher grid. */
  tool: Accessor<string | null>;
  /** Opens the dock on one tool. */
  openTool: (id: string) => void;
  setTool: (id: string | null) => void;
  /** Artifact the artifacts panel should show; set by timeline "Open" controls. */
  artifactId: Accessor<string | null>;
  selectArtifact: (id: string | null) => void;
  /** File the file viewer shows, with an optional 1-based line to scroll to. */
  file: Accessor<{ path: string; line?: number } | null>;
  /** Opens the dock on the file viewer at a path (and line). */
  openFile: (path: string, line?: number) => void;
  /** Item shown by the preview tool, e.g. a skill opened from Customize. */
  preview: Accessor<Preview | null>;
  /** Opens the dock on a preview. */
  openPreview: (preview: Preview) => void;
  setOpen: (open: boolean) => void;
  toggle: () => void;
  toggleExpanded: () => void;
}

const DockContext = createContext<DockState>();

/** Tools that have a panel; the others open the launcher grid until they are built. */
const PANELS = new Set(["file", "changes", "artifacts", "schedules", "context", "preview"]);

/** Open and expanded state of the right dock, shared by the shell and the screens. */
export function DockProvider(props: ParentProps) {
  const [open, setOpenSignal] = createSignal(false);
  const [expanded, setExpanded] = createSignal(false);
  const [tool, setToolSignal] = createSignal<string | null>(null);
  const [artifactId, selectArtifact] = createSignal<string | null>(null);
  const [file, setFile] = createSignal<{ path: string; line?: number } | null>(null);
  const [preview, setPreview] = createSignal<Preview | null>(null);
  const setTool = (id: string | null) => setToolSignal(id && PANELS.has(id) ? id : null);
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    if (!value) setExpanded(false);
  };
  return (
    <DockContext.Provider
      value={{
        open,
        expanded,
        tool,
        setTool,
        artifactId,
        selectArtifact,
        file,
        openFile: (path: string, line?: number) => {
          setFile({ path, line });
          setTool("file");
          setOpenSignal(true);
        },
        preview,
        openPreview: (value: Preview) => {
          setPreview(value);
          setTool("preview");
          setOpenSignal(true);
        },
        openTool: (id: string) => {
          setTool(id);
          setOpenSignal(true);
        },
        setOpen,
        toggle: () => setOpen(!open()), toggleExpanded: () => setExpanded(!expanded()) }}
    >
      {props.children}
    </DockContext.Provider>
  );
}

export function useDock(): DockState | undefined {
  return useContext(DockContext);
}

export const DOCK_TOOLS = [
  { id: "file", label: "File", icon: FileText },
  { id: "changes", label: "Changes", icon: Diff },
  { id: "artifacts", label: "Artifacts", icon: LayoutTemplate },
  { id: "schedules", label: "Schedules", icon: Clock },
  { id: "context", label: "Context", icon: Gauge },
  { id: "pull-requests", label: "Pull Requests", icon: GitPullRequest },
  { id: "terminal", label: "Terminal", icon: SquareTerminal },
  { id: "browser", label: "Browser", icon: Globe },
  { id: "canvas", label: "Canvas", icon: Brush },
  { id: "side-chat", label: "Side chat", icon: MessageCircle },
] as const;

const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Session id of a /session/:id route, else null. */
export function sessionIdOf(pathname: string): string | null {
  const m = /^\/session\/([^/]+)/.exec(pathname);
  return m ? decodeURIComponent(m[1]!) : null;
}

/** Right dock: its own top bar and either the launcher grid or the chosen tool. */
export function RightDock(props: { class?: string }) {
  const dock = useDock();
  const data = useShellData();
  const location = useLocation();
  const sessionId = () => sessionIdOf(location.pathname);
  const active = () =>
    dock?.tool() === "preview" ? { label: dock.preview()?.title ?? "Preview" } : DOCK_TOOLS.find((t) => t.id === dock?.tool());
  return (
    <aside
      aria-label="Tools"
      data-dock={dock?.expanded() ? "expanded" : "open"}
      class={cn(
        "flex min-h-0 min-w-0 flex-col border-s border-hairline bg-background",
        "animate-in fade-in-0 slide-in-from-right-4 duration-200 ease-out motion-reduce:animate-none",
        props.class,
      )}
    >
      <header class="flex h-11 shrink-0 items-center gap-1 px-3">
        <Show
          when={active()}
          fallback={
            <button type="button" aria-label="New tab" title="New tab" class={ICON_BUTTON}>
              <Plus size={16} />
            </button>
          }
        >
          {(t) => (
            <>
              <button type="button" aria-label="All tools" title="All tools" class={ICON_BUTTON} onClick={() => dock?.setTool(null)}>
                <ChevronLeft size={16} />
              </button>
              <span data-dock-title class="min-w-0 truncate text-[13px] leading-4 text-foreground">{t().label}</span>
            </>
          )}
        </Show>
        <span class="flex-1" />
        <button
          type="button"
          aria-label={dock?.expanded() ? "Restore" : "Expand"}
          title={dock?.expanded() ? "Restore" : "Expand"}
          class={ICON_BUTTON}
          onClick={() => dock?.toggleExpanded()}
        >
          {dock?.expanded() ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
        </button>
        <button type="button" aria-label="Close tools" title="Close tools" class={ICON_BUTTON} onClick={() => dock?.setOpen(false)}>
          <PanelRight size={16} />
        </button>
      </header>
      <Switch fallback={<Launcher onPick={(id) => dock?.setTool(id)} />}>
        <Match when={dock?.tool() === "file"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to see its files.</p>}
          >
            {(id) => <FilesPanel sessionId={id} file={dock?.file()} onOpen={(path) => dock?.openFile(path)} />}
          </Show>
        </Match>
        <Match when={dock?.tool() === "changes"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to see its changes.</p>}
          >
            {(id) => <ChangesPanel sessionId={id} busy={() => data.sessions().find((x) => x.id === id)?.busy ?? false} />}
          </Show>
        </Match>
        <Match when={dock?.tool() === "artifacts"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to see its artifacts.</p>}
          >
            {(id) => <ArtifactsPanel sessionId={id} selectedId={dock?.artifactId()} />}
          </Show>
        </Match>
        <Match when={dock?.tool() === "schedules"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to see its schedules.</p>}
          >
            {(id) => <SchedulesPanel sessionId={id} />}
          </Show>
        </Match>
        <Match when={dock?.tool() === "preview" && dock.preview()}>
          {(preview) => <PreviewPanel preview={preview()} />}
        </Match>
        <Match when={dock?.tool() === "context"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to see its context.</p>}
          >
            {(id) => <ContextTab sessionId={id} />}
          </Show>
        </Match>
      </Switch>
    </aside>
  );
}

function Launcher(props: { onPick: (id: string) => void }) {
  return (
      <div class="flex min-h-0 flex-1 items-center justify-center overflow-y-auto p-6">
        <div class="grid grid-cols-3 gap-3">
          <For each={DOCK_TOOLS}>
            {(tool) => (
              <button
                type="button"
                data-dock-tool={tool.id}
                onClick={() => props.onPick(tool.id)}
                class={cn(
                  "flex h-[86px] w-[110px] flex-col items-center justify-center gap-2 rounded-xl border border-hairline",
                  "text-[12px] leading-4 text-foreground transition-colors duration-120",
                  "hover:border-hairline-strong hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                )}
              >
                <tool.icon size={16} class="text-icon-muted" />
                {tool.label}
              </button>
            )}
          </For>
        </div>
      </div>
  );
}
