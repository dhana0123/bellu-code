import type { Event, ProjectInfo, ProjectUpdateRequest } from "@bellucode/client";
import { createSignal, type Accessor } from "solid-js";
import type { BelluClient } from "../events/provider";
import type { OpenScan } from "../scanners/open-scan";

export interface ProjectsStore {
  /** Open projects in the server's order. */
  list: Accessor<readonly ProjectInfo[]>;
  loaded: Accessor<boolean>;
  error: Accessor<unknown>;
  reload(): Promise<void>;
  /** Inserts a project, or replaces the one with the same id in place. */
  upsert(p: ProjectInfo): void;
  remove(id: string): void;
  add(path: string, opts?: { create?: boolean; name?: string }): Promise<ProjectInfo>;
  update(id: string, patch: ProjectUpdateRequest): Promise<ProjectInfo>;
  close(id: string): Promise<void>;
  /** Applies a stream event: project.updated, project.deleted and server.resync; other events are ignored. */
  handle(event: Event): void;
}

/** The project operations of a client; a client without them (a partial test double) gives undefined. */
function ops(client: BelluClient): BelluClient["project"] | undefined {
  return (client as Partial<BelluClient>).project;
}

function unsupported(): Error {
  return new Error("The server client has no project operations");
}

/**
 * The project list of the shell. It is the only source of project names, so a project without sessions still
 * appears. A client without `project` leaves the list empty instead of failing. `openScan`, when given, is asked
 * to scan a project after `add` succeeds; it never delays or fails the add.
 */
export function createProjectsStore(client: BelluClient, openScan?: OpenScan): ProjectsStore {
  const [list, setList] = createSignal<readonly ProjectInfo[]>([]);
  const [loaded, setLoaded] = createSignal(false);
  const [error, setError] = createSignal<unknown>(null);

  const upsert = (p: ProjectInfo) =>
    setList((prev) => (prev.some((x) => x.id === p.id) ? prev.map((x) => (x.id === p.id ? p : x)) : [...prev, p]));
  const remove = (id: string) => setList((prev) => (prev.some((x) => x.id === id) ? prev.filter((x) => x.id !== id) : prev));

  const reload = async () => {
    const api = ops(client);
    try {
      if (!api || typeof api.list !== "function") return;
      const result = await api.list();
      setList(result.data ?? []);
      setError(null);
    } catch (e) {
      setError(e);
    } finally {
      setLoaded(true);
    }
  };

  const need = () => {
    const api = ops(client);
    if (!api) throw unsupported();
    return api;
  };

  return {
    list,
    loaded,
    error,
    reload,
    upsert,
    remove,
    async add(path, opts) {
      const created = await need().create({ path, ...(opts?.create ? { create: true as const } : {}), ...(opts?.name ? { name: opts.name } : {}) });
      upsert(created);
      void openScan?.openProject(created.root, { missing: created.missing }).catch(() => undefined);
      return created;
    },
    async update(id, patch) {
      const updated = await need().update(id, patch);
      upsert(updated);
      return updated;
    },
    async close(id) {
      await need().delete(id);
      remove(id);
    },
    handle(event) {
      if (event.type === "project.updated") upsert(event.data.project);
      else if (event.type === "project.deleted") remove(event.data.id);
      else if (event.type === "server.resync") void reload();
    },
  };
}
