import type { SessionInfo } from "@bellucode/client";
import { createContext, createMemo, createSignal, onCleanup, onMount, untrack, useContext, type Accessor, type ParentProps } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { mergeProjects } from "../projects/logic/merge";
import { initMarkers, markSeen, unreadCount } from "../projects/logic/seen";
import { createProjectsStore, type ProjectsStore } from "../projects/store";
import { createSessionsStore } from "../state/sessions";
import type { ProjectEntry } from "./logic/projects";
import { readSeen, writeSeen } from "./logic/storage";

export interface ShellData {
  /** Newest first, ties by id. */
  sessions: Accessor<readonly SessionInfo[]>;
  projects: Accessor<readonly ProjectEntry[]>;
  projectIndex: Accessor<ReadonlyMap<string, ProjectEntry>>;
  /** The project list store: add, update and close projects through it. */
  projectStore: ProjectsStore;
  /** Sessions of the project updated since the user last looked at it. */
  unread: (projectId: string) => number;
  /** When the project was last seen (ms); sessions updated after it are unread. Infinity when there is no marker. */
  seenAt: (projectId: string) => number;
  /** Marks the project as seen now; also used by "Clear notifications". */
  markSeen: (projectId: string) => void;
  loaded: Accessor<boolean>;
  error: Accessor<unknown>;
  reload: () => Promise<void>;
  /** Ticks every 30s so relative ages stay current. */
  now: Accessor<number>;
}

const ShellDataContext = createContext<ShellData>();

/** Loads the session list once for the whole shell and keeps it in sync with the event stream. */
export function ShellDataProvider(props: ParentProps) {
  const client = useClient();
  const events = useEvents();
  const store = createSessionsStore();
  const [loaded, setLoaded] = createSignal(false);
  const [error, setError] = createSignal<unknown>(null);
  const [now, setNow] = createSignal(Date.now());

  const sessions = createMemo(() =>
    Object.values(store.state.sessions).sort((a, b) => b.time_updated - a.time_updated || a.id.localeCompare(b.id)),
  );
  const projectStore = createProjectsStore(client);
  const projects = createMemo(() => mergeProjects(projectStore.list(), sessions()));
  const projectIndex = createMemo(() => new Map(projects().map((p) => [p.key, p] as const)));

  const [seen, setSeen] = createSignal(readSeen());
  const updateSeen = (next: ReturnType<typeof readSeen>) => {
    setSeen(next);
    writeSeen(next);
  };
  const unread = (projectId: string) => unreadCount(sessions(), seen(), projectId);
  const seenAt = (projectId: string) => seen()[projectId] ?? Number.POSITIVE_INFINITY;
  const markProjectSeen = (projectId: string) => untrack(() => updateSeen(markSeen(seen(), projectId, Date.now())));

  const reload = async () => {
    try {
      const result = await client.session.list({ all: true });
      store.loadSessions(result.data ?? []);
      setError(null);
    } catch (e) {
      setError(e);
    } finally {
      setLoaded(true);
    }
  };

  onMount(() => {
    const off = events.listen((event) => {
      if (event.type === "server.resync") void reload();
      else store.dispatch(event);
      projectStore.handle(event);
    });
    const tick = setInterval(() => setNow(Date.now()), 30_000);
    onCleanup(() => {
      off();
      clearInterval(tick);
    });
    void reload();
    // Projects seen for the first time start with nothing unread.
    void projectStore.reload().then(() => {
      if (!projectStore.error()) updateSeen(initMarkers(seen(), projectStore.list().map((p) => p.id), Date.now()));
    });
  });

  return (
    <ShellDataContext.Provider value={{ sessions, projects, projectIndex, projectStore, unread, seenAt, markSeen: markProjectSeen, loaded, error, reload, now }}>
      {props.children}
    </ShellDataContext.Provider>
  );
}

export function useShellData(): ShellData {
  const ctx = useContext(ShellDataContext);
  if (!ctx) throw new Error("useShellData must be used inside ShellDataProvider");
  return ctx;
}
