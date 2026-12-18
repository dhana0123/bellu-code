import type { SessionInfo } from "@bellucode/client";
import { createContext, createMemo, createSignal, onCleanup, onMount, useContext, type Accessor, type ParentProps } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { createSessionsStore } from "../state/sessions";
import { deriveProjects, type ProjectEntry } from "./logic/projects";

export interface ShellData {
  /** Newest first, ties by id. */
  sessions: Accessor<readonly SessionInfo[]>;
  projects: Accessor<readonly ProjectEntry[]>;
  projectIndex: Accessor<ReadonlyMap<string, ProjectEntry>>;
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
  // The oldest project is the one sessions fall into without an explicit project.
  const defaultKey = createMemo(() => {
    const list = sessions();
    return list.length ? list[list.length - 1].project_id : undefined;
  });
  const projects = createMemo(() => deriveProjects(sessions(), new Map(), defaultKey()));
  const projectIndex = createMemo(() => new Map(projects().map((p) => [p.key, p] as const)));

  const reload = async () => {
    try {
      const result = await client.session.list();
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
    });
    const tick = setInterval(() => setNow(Date.now()), 30_000);
    onCleanup(() => {
      off();
      clearInterval(tick);
    });
    void reload();
  });

  return (
    <ShellDataContext.Provider value={{ sessions, projects, projectIndex, loaded, error, reload, now }}>
      {props.children}
    </ShellDataContext.Provider>
  );
}

export function useShellData(): ShellData {
  const ctx = useContext(ShellDataContext);
  if (!ctx) throw new Error("useShellData must be used inside ShellDataProvider");
  return ctx;
}
