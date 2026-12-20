import { cn } from "@bellucode/ui";
import { useLocation } from "@solidjs/router";
import { Brush, Clock, Diff, Gauge, FileText, GitPullRequest, Globe, LayoutTemplate, Maximize2, MessageCircle, Minimize2, PanelRight, SquareTerminal, X } from "lucide-solid";
import { createComputed, createContext, createSignal, For, on, untrack, lazy, Match, Show, Suspense, Switch, useContext, type Accessor, type JSX, type ParentProps } from "solid-js";
import { Dynamic } from "solid-js/web";
import { NewTabMenu } from "./new-tab-menu";
// The terminal (and xterm) loads only when a terminal tab opens, keeping it out of the first page load.
const TerminalPanel = lazy(() => import("../session/terminal-panel").then((m) => ({ default: m.TerminalPanel })));
import { ArtifactsPanel } from "../session/artifacts-panel";
import { ChangesPanel } from "../session/changes-panel";
import { ContextTab } from "../session/context-tab";
import { FilesPanel } from "../session/files-panel";
import { PreviewPanel, type Preview } from "./preview-panel";
import { SchedulesPanel } from "../session/schedules-panel";
import { useShellData } from "./shell-data";

/** Content a page shows as a tab of the dock, such as the details of a finding or its file. */
export interface DockPanel {
  /** Identifies the tab; opening a panel with a key that is open replaces that tab. */
  key: string;
  title: () => string;
  render: () => JSX.Element;
}

interface DockState {
  open: Accessor<boolean>;
  expanded: Accessor<boolean>;
  /** Tool shown in the dock; null shows the launcher grid. */
  tool: Accessor<string | null>;
  /** Tools open as tabs, in the order they were opened. */
  tools: Accessor<readonly string[]>;
  /** Closes a tool tab; the next tab, or the launcher, takes its place. */
  closeTool: (id: string) => void;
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
  /** Page tabs, in the order they were opened. */
  panels: Accessor<readonly DockPanel[]>;
  /** The page tab the panel tool shows. */
  panel: Accessor<DockPanel | null>;
  /** Opens (or replaces) a page tab and shows it. */
  openPanel: (panel: DockPanel) => void;
  selectPanel: (key: string) => void;
  /** Closes a page tab; closing the last one closes the dock. */
  closePanel: (key: string) => void;
  /** Closes every page tab. */
  clearPanels: () => void;
  setOpen: (open: boolean) => void;
  toggle: () => void;
  toggleExpanded: () => void;
}

const DockContext = createContext<DockState>();

/** Tools that have a panel; the others open the launcher grid until they are built. */
const PANELS = new Set(["file", "changes", "artifacts", "schedules", "context", "terminal", "preview", "panel"]);

/** Open and expanded state of the right dock, shared by the shell and the screens. */
/** What the dock holds for one scope (a session, or "page" for every screen outside a session). */
interface DockSnapshot {
  open: boolean;
  expanded: boolean;
  tool: string | null;
  tools: readonly string[];
  artifactId: string | null;
  file: { path: string; line?: number } | null;
  preview: Preview | null;
  panels: readonly DockPanel[];
  activeKey: string | null;
}

const EMPTY_DOCK: DockSnapshot = { open: false, expanded: false, tool: null, tools: [], artifactId: null, file: null, preview: null, panels: [], activeKey: null };

/**
 * Open and expanded state of the right dock, shared by the shell and the screens.
 * With a `scope`, each scope keeps its own dock: switching scope stores the current dock and restores the one
 * last used there (closed the first time), so a session's tabs never show up in another session or in Settings.
 */
export function DockProvider(props: ParentProps<{ scope?: Accessor<string> }>) {
  const [open, setOpenSignal] = createSignal(false);
  const [expanded, setExpanded] = createSignal(false);
  const [tool, setToolSignal] = createSignal<string | null>(null);
  const [tools, setTools] = createSignal<readonly string[]>([]);
  const [artifactId, selectArtifact] = createSignal<string | null>(null);
  const [file, setFile] = createSignal<{ path: string; line?: number } | null>(null);
  const [preview, setPreview] = createSignal<Preview | null>(null);
  const [panels, setPanels] = createSignal<readonly DockPanel[]>([]);
  const [activeKey, setActiveKey] = createSignal<string | null>(null);
  const panel = () => panels().find((p) => p.key === activeKey()) ?? null;
  const saved = new Map<string, DockSnapshot>();
  const scope = props.scope;
  if (scope) {
    let prev = untrack(scope);
    createComputed(
      on(
        scope,
        (next) => {
          if (next === prev) return;
          saved.set(prev, {
            open: open(),
            expanded: expanded(),
            tool: tool(),
            tools: tools(),
            artifactId: artifactId(),
            file: file(),
            preview: preview(),
            panels: panels(),
            activeKey: activeKey(),
          });
          const state = saved.get(next) ?? EMPTY_DOCK;
          setOpenSignal(state.open);
          setExpanded(state.expanded);
          setToolSignal(state.tool);
          setTools(state.tools);
          selectArtifact(state.artifactId);
          setFile(state.file);
          setPreview(state.preview);
          setPanels(state.panels);
          setActiveKey(state.activeKey);
          prev = next;
        },
        { defer: true },
      ),
    );
  }
  /** Shows a tool; a tool other than the page panels also becomes (or stays) a tab. */
  const setTool = (id: string | null) => {
    const next = id && PANELS.has(id) ? id : null;
    if (next && next !== "panel") setTools((list) => (list.includes(next) ? list : [...list, next]));
    setToolSignal(next);
  };
  const closeTool = (id: string) => {
    const list = tools();
    const at = list.indexOf(id);
    if (at < 0) return;
    const rest = list.filter((t) => t !== id);
    setTools(rest);
    if (tool() !== id) return;
    if (rest.length > 0) setToolSignal(rest[Math.min(at, rest.length - 1)]!);
    else setToolSignal(panels().length > 0 ? "panel" : null);
  };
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
        tools,
        closeTool,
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
        panels,
        panel,
        openPanel: (value: DockPanel) => {
          setPanels((list) => (list.some((p) => p.key === value.key) ? list.map((p) => (p.key === value.key ? value : p)) : [...list, value]));
          setActiveKey(value.key);
          setTool("panel");
          setOpenSignal(true);
        },
        selectPanel: (key: string) => {
          if (!panels().some((p) => p.key === key)) return;
          setActiveKey(key);
          setTool("panel");
        },
        closePanel: (key: string) => {
          const list = panels();
          const at = list.findIndex((p) => p.key === key);
          if (at < 0) return;
          const rest = list.filter((p) => p.key !== key);
          setPanels(rest);
          if (rest.length === 0) {
            setActiveKey(null);
            if (tool() === "panel") {
              const others = tools();
              if (others.length > 0) setToolSignal(others[others.length - 1]!);
              else {
                setTool(null);
                setOpen(false);
              }
            }
            return;
          }
          if (activeKey() === key) setActiveKey(rest[Math.min(at, rest.length - 1)]!.key);
        },
        clearPanels: () => {
          setPanels([]);
          setActiveKey(null);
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
  const toolLabel = (id: string) => (id === "preview" ? (dock?.preview()?.title ?? "Preview") : (DOCK_TOOLS.find((t) => t.id === id)?.label ?? id));
  const toolIcon = (id: string) => DOCK_TOOLS.find((t) => t.id === id)?.icon;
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
      <header class="flex h-11 shrink-0 items-center gap-1 px-2">
        <div role="tablist" aria-label="Open tabs" class="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto">
          <For each={dock?.tools() ?? []}>
            {(id) => (
              <DockTab
                key={`tool:${id}`}
                title={toolLabel(id)}
                icon={toolIcon(id)}
                active={dock?.tool() === id}
                onSelect={() => dock?.setTool(id)}
                onClose={() => dock?.closeTool(id)}
              />
            )}
          </For>
          <For each={dock?.panels() ?? []}>
            {(tab) => (
              <DockTab
                key={tab.key}
                title={tab.title()}
                active={dock?.tool() === "panel" && dock.panel()?.key === tab.key}
                onSelect={() => dock?.selectPanel(tab.key)}
                onClose={() => dock?.closePanel(tab.key)}
              />
            )}
          </For>
          <NewTabMenu
            sessionId={sessionId()}
            tools={BUILT_TOOLS()}
            onOpenTool={(id) => dock?.openTool(id)}
            onOpenFile={(path) => dock?.openFile(path)}
          />
        </div>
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
        <Match when={dock?.tool() === "terminal"}>
          <Show
            when={sessionId()}
            keyed
            fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">Open a session to use its terminal.</p>}
          >
            {(id) => (
              <Suspense fallback={<p class="px-3 py-4 text-[13px] text-muted-foreground">Loading terminal…</p>}>
                <TerminalPanel sessionId={id} />
              </Suspense>
            )}
          </Show>
        </Match>
        <Match when={dock?.tool() === "panel" && dock.panel()}>
          {(panel) => (
            <div role="tabpanel" data-dock-panel={panel().key} class="flex min-h-0 flex-1 flex-col overflow-y-auto">
              {panel().render()}
            </div>
          )}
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

/** One tab of the dock: icon, title and a close button. The active tab's title carries data-dock-title. */
function DockTab(props: {
  key: string;
  title: string;
  icon?: (p: { size?: number; class?: string }) => JSX.Element;
  active: boolean;
  onSelect: () => void;
  onClose: () => void;
}) {
  return (
    <div
      data-dock-tab={props.key}
      data-active={props.active ? "true" : undefined}
      class={cn(
        "group flex h-7 max-w-56 shrink-0 items-center gap-1 rounded-md ps-2 pe-0.5 text-[12px] leading-4 transition-colors duration-120",
        props.active ? "bg-hover text-foreground" : "text-muted-foreground hover:bg-hover/60 hover:text-foreground",
      )}
    >
      <button
        type="button"
        role="tab"
        aria-selected={props.active}
        title={props.title}
        onClick={() => props.onSelect()}
        class="flex min-w-0 items-center gap-1.5 truncate rounded-sm text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <Show when={props.icon}>{(I) => <Dynamic component={I()} size={13} class="shrink-0 text-icon-muted" />}</Show>
        <span class="truncate" data-dock-title={props.active ? "" : undefined}>
          {props.title}
        </span>
      </button>
      <button
        type="button"
        aria-label={`Close ${props.title}`}
        onClick={() => props.onClose()}
        class="inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-icon-muted opacity-0 group-hover:opacity-100 hover:bg-hover hover:text-foreground focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[active=true]:opacity-100"
        data-active={props.active ? "true" : undefined}
      >
        <X size={12} />
      </button>
    </div>
  );
}

/** Tools the dock can open: the ones with a panel. */
export const BUILT_TOOLS = () => DOCK_TOOLS.filter((t) => PANELS.has(t.id));

function Launcher(props: { onPick: (id: string) => void }) {
  return (
      <div class="flex min-h-0 flex-1 items-center justify-center overflow-y-auto p-6">
        <div class="grid grid-cols-3 gap-3">
          <For each={BUILT_TOOLS()}>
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
